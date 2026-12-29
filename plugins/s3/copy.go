package main

import (
	"context"
	"errors"

	"github.com/minio/minio-go/v7"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func copyFields(bucketHelp, keyHelp string) []plugin.Field {
	return []plugin.Field{
		boundBucketField(bucketHelp),
		keyField(keyHelp),
		// Local, because what a grant on this capability is checked against
		// is object names — `key`, and `dest-key` through ScopeAlso — and
		// never the bucket either one sits in, and a destination bucket is a
		// place the operator never named. Without this, "copy
		// reports/q1.csv" authorized writing those bytes into any bucket the
		// credentials reach, which is Field.Local's own stated case: a
		// destination is a destination whether or not it is on this machine,
		// and a caller may not choose one for a record a grant only authorized
		// copying. Named in ScopeAlso instead, it would be judged against
		// grants written for object names: a bucket called "reports" passing
		// a grant on the reports/ prefix is no judgement at all.
		//
		// It costs nothing to take away: destination() below already defaults
		// it to the source bucket, so copying and renaming within one bucket
		// — the common case, and the only one an agent has ever needed —
		// reads exactly the same. A person at a terminal still has it.
		{Name: "dest-bucket", Type: plugin.String, Local: true,
			Help: "destination bucket; the source bucket if omitted",
			Live: true, Suggest: suggestBuckets},
		{Name: "dest-key", Type: plugin.String, Required: true, Help: "destination object name"},
	}
}

// refuseIfTaken stops a copy or a move from writing over an object that is
// already there.
//
// Local on dest-bucket closes the cross-bucket write, and ScopeAlso puts
// dest-key in front of the grant beside `key`; this closes the rest of it. A
// grant that covers the name an object is written under still says nothing
// about what is stored there already, so within one bucket a grant on app/
// would otherwise let "copy app/new.json" destroy app/settings.json — the
// same hole, one container in.
//
// kv.rename settled this for the identical shape and its sentence transfers
// unchanged: "a grant scoped to the key being renamed says nothing at all
// about the one being clobbered". Refusing turns both capabilities into
// something the `key` scope can honestly bound — the worst they do is add an
// object, never destroy one.
//
// Stat-then-copy has a window, and it is the narrower risk: losing the race
// means overwriting an object created in the last few milliseconds, where
// leaving this out means overwriting anything at all. minio-go's CopyObject
// has no conditional-destination option to close it properly.
func refuseIfTaken(ctx context.Context, client *minio.Client, verb, bucket, key string, req plugin.Request) *view.Error {
	if _, err := client.StatObject(ctx, bucket, key, minio.StatObjectOptions{}); err == nil {
		return view.Errorf("s3."+verb+".taken", "%s already exists", address(bucket, key)).
			WithHint("writing over it would destroy what it holds — remove it first: " + rmCall(req, bucket, key)).
			WithInput("dest-key")
	} else if minio.ToErrorResponse(err).StatusCode != 404 {
		// Anything other than "not there" is not permission to proceed: a 403
		// on the destination means the credentials cannot see it, not that it
		// is absent.
		return classify(err, req)
	}
	return nil
}

// refuseOntoItself stops a copy or a move whose destination is its source,
// before anything is asked of the server. refuseIfTaken stopped it too, with the
// hint that frees a taken destination: the command that removes the object, which
// here is the only one there is.
func refuseOntoItself(verb, done string, req plugin.Request) *view.Error {
	bucket, key := destination(req)
	if bucket != req.String("bucket") || key != req.String("key") {
		return nil
	}
	return view.Errorf("s3."+verb+".same", "%s is what is %s and where it would go", address(bucket, key), done).
		WithHint(req.Surface().InputName("dest-key") + " takes another name").WithInput("dest-key")
}

// unlessTaken ends a preview, which asks the server nothing and so cannot know
// whether refuseIfTaken will stop the call it is a preview of.
const unlessTaken = ", unless that key is taken"

// notCopied classifies the refusal of a copy, which names two buckets: the answer
// that one of them does not exist need not say which, and was read as the
// source's. The destination is asked for, on the way out.
func notCopied(ctx context.Context, client *minio.Client, err error, req plugin.Request) *view.Error {
	source := req.String("bucket")
	dest, _ := destination(req)
	var answer minio.ErrorResponse
	if errors.As(err, &answer) && answer.Code == minio.NoSuchBucket && dest != source {
		if exists, berr := client.BucketExists(ctx, dest); berr == nil {
			answer.BucketName = source
			if !exists {
				answer.BucketName = dest
			}
			err = answer
		}
	}
	return classify(err, req)
}

// destination resolves dest-bucket/dest-key, defaulting the bucket to the
// source's own — the common case (renaming or copying within one bucket)
// should not require repeating it.
func destination(req plugin.Request) (bucket, key string) {
	bucket = req.String("dest-bucket")
	if bucket == "" {
		bucket = req.String("bucket")
	}
	return bucket, req.String("dest-key")
}

// s3.object.copy duplicates an object server-side — CopyObject never reads
// the bytes through this process — mirroring kv.copy's own shape: a new
// name, the original untouched.
func s3ObjectCopyCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID: "s3.object.copy", Summary: "Copy an object to a new bucket/key", Safety: plugin.Write,
		Keywords:   []string{"cp", "duplicate", "clone"},
		NeedsGrant: true, Scope: "key",
		// Where the copy lands as well as what it copies, as kv.rename
		// declares new-name. Object names are what the read grants here are
		// scoped by, so a copy checked only at its source moved bytes out
		// from under one grant and in under another: a copy grant for one
		// key under reports/ plus a read grant for scratch/ were, put
		// together, a read of that key — copied into scratch/, then read
		// there. It also writes an object, and a grant on reports/ said
		// nothing about writing one anywhere else in the bucket.
		ScopeAlso: []string{"dest-key"},
		Description: "Copies server-side; the content never passes through this process. " +
			"Refuses if the destination key already exists rather than writing over it: a grant covers " +
			"both keys' names and says nothing about the object it would replace. " + quotedKeyNote + "\n\n" +
			boundBucketNote,
		Agent: "Copies server-side; the content never passes through this process. Refused when the destination " +
			"key already exists. The grant must cover both the source key and `dest-key`. " +
			boundBucketAgentNote,
		Run: runObjectCopy,
	}, copyFields("source bucket", "object to copy")...)
}

func runObjectCopy(ctx context.Context, req plugin.Request) (view.View, error) {
	if verr := quotedKey(req, "dest-key"); verr != nil {
		return nil, verr
	}
	run := func(ctx context.Context, client *minio.Client) (view.View, error) {
		srcBucket, srcKey := req.String("bucket"), req.String("key")
		dstBucket, dstKey := destination(req)
		if verr := refuseOntoItself("copy", "copied", req); verr != nil {
			return nil, verr
		}
		if req.DryRun {
			return view.Text{Body: "would copy " + address(srcBucket, srcKey) + " to " + address(dstBucket, dstKey) +
				unlessTaken}, nil
		}
		// After the dry-run branch on purpose: a dry run must send nothing at
		// all, so it says that this refusal is possible and not whether it comes.
		if verr := refuseIfTaken(ctx, client, "copy", dstBucket, dstKey, req); verr != nil {
			return nil, verr
		}
		_, err := client.CopyObject(ctx,
			minio.CopyDestOptions{Bucket: dstBucket, Object: dstKey},
			minio.CopySrcOptions{Bucket: srcBucket, Object: srcKey})
		if err != nil {
			return nil, notCopied(ctx, client, err, req)
		}
		return view.Text{Body: "copied " + address(srcBucket, srcKey) + " to " + address(dstBucket, dstKey)}, nil
	}
	return withClient(ctx, req, onDrawnKey(req, "s3.object.copy", true, run))
}

// s3.object.rename is copy followed by removing the source — S3 has no
// native rename, every tool that offers one composes these same two calls.
// Doing it as one capability means one grant-scoped call rather than two,
// and a partial failure (the copy lands, the delete does not) is reported
// rather than left for the caller to notice a duplicate exists.
func s3ObjectRenameCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID: "s3.object.rename", Summary: "Move an object to a new bucket/key", Safety: plugin.Write,
		Keywords:   []string{"mv", "relocate"},
		NeedsGrant: true, Scope: "key",
		// s3.object.copy's reason, and the very move kv.rename's own
		// ScopeAlso was declared for: the object leaves one name for another,
		// and the grant has to cover the one it arrives at.
		ScopeAlso: []string{"dest-key"},
		Description: "S3 has no native rename — this copies server-side, then removes the " +
			"source. If the copy succeeds and the remove fails, the object exists in both " +
			"places and the failure says so rather than reporting success. " + quotedKeyNote + "\n\n" +
			boundBucketNote,
		Agent: "Copies server-side, then removes the source. If the copy lands and the remove fails the object " +
			"exists in both places and the failure says so. The grant must cover both the source key and " +
			"`dest-key`. " + boundBucketAgentNote,
		Run: runObjectRename,
	}, copyFields("source bucket", "object to move")...)
}

func runObjectRename(ctx context.Context, req plugin.Request) (view.View, error) {
	if verr := quotedKey(req, "dest-key"); verr != nil {
		return nil, verr
	}
	run := func(ctx context.Context, client *minio.Client) (view.View, error) {
		srcBucket, srcKey := req.String("bucket"), req.String("key")
		dstBucket, dstKey := destination(req)
		if verr := refuseOntoItself("rename", "moved", req); verr != nil {
			return nil, verr
		}
		if req.DryRun {
			return view.Text{Body: "would move " + address(srcBucket, srcKey) + " to " + address(dstBucket, dstKey) +
				unlessTaken}, nil
		}
		if verr := refuseIfTaken(ctx, client, "rename", dstBucket, dstKey, req); verr != nil {
			return nil, verr
		}
		_, err := client.CopyObject(ctx,
			minio.CopyDestOptions{Bucket: dstBucket, Object: dstKey},
			minio.CopySrcOptions{Bucket: srcBucket, Object: srcKey})
		if err != nil {
			return nil, notCopied(ctx, client, err, req)
		}
		// Not classified: the code that matters here is not "why did the
		// remove fail" but "the object now exists in two places" — a state
		// only this capability can produce, and the one the caller has to
		// act on. The underlying reason travels in the message.
		if err := client.RemoveObject(ctx, srcBucket, srcKey, minio.RemoveObjectOptions{}); err != nil {
			return nil, view.Errorf("s3.rename.partial",
				"copied to %s but could not remove the source %s: %v",
				address(dstBucket, dstKey), address(srcBucket, srcKey), err)
		}
		return view.Text{Body: "moved " + address(srcBucket, srcKey) + " to " + address(dstBucket, dstKey)}, nil
	}
	return withClient(ctx, req, onDrawnKey(req, "s3.object.rename", true, run))
}
