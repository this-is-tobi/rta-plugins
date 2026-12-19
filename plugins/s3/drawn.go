package main

import (
	"context"
	"strings"

	"github.com/minio/minio-go/v7"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// keyDrawing answers a refusal that no object is at the call's own key, when
// the key is a list's drawing of a key an object is at in bucket, with the call
// on that key made again as capability id (plugin.Drawing).
//
// A read refused with the listing the agent had copied the cell from, and a
// removal answered "nothing removed" while the object it meant stayed. The
// object is looked for before the call on it is offered, and a look the
// credentials are refused finds nothing, so the answer is then the one it
// always was.
func keyDrawing(ctx context.Context, client *minio.Client, req plugin.Request, bucket, id string, bound bool) plugin.Drawing {
	return plugin.Drawing{
		Code: "s3.object.notfound", Input: "key", What: "key",
		Exists: func(name string) bool {
			_, err := client.StatObject(ctx, bucket, name, minio.StatObjectOptions{})
			return err == nil
		},
		Retry: againOn(req, id, bound),
	}
}

// onDrawnKey is fn, with its refusal that no object is at the call's key
// answered by keyDrawing. Only a refusal about the key input is: a
// download's NoSuchKey may name a key its listing found, and that is no
// drawing anybody copied.
func onDrawnKey(req plugin.Request, id string, bound bool,
	fn func(context.Context, *minio.Client) (view.View, error)) func(context.Context, *minio.Client) (view.View, error) {
	return func(ctx context.Context, client *minio.Client) (view.View, error) {
		v, err := fn(ctx, client)
		return v, keyDrawing(ctx, client, req, req.String("bucket"), id, bound).Answer(err, req)
	}
}

// againOn is the call req makes, capability id, made again on another key,
// with the inputs it was given kept: dest-key, the bucket, and a person's
// --out and --dest-bucket. The bucket is Local on every capability that takes
// a key but s3.object.show (bound), and out and dest-bucket are Local
// everywhere, so over MCP those are the operator's and the call carries none
// of them: an agent's call on the key runs against the bucket the operator
// configured, as the one it made did.
func againOn(req plugin.Request, id string, bound bool) func(key string) string {
	return func(key string) string {
		mcp := req.Surface() == plugin.SurfaceMCP
		args := []plugin.Arg{{Name: "key", Value: key, Positional: true}}
		if dest := req.String("dest-key"); dest != "" {
			args = append(args, plugin.Arg{Name: "dest-key", Value: dest})
		}
		if !bound || !mcp {
			args = append(args, plugin.Arg{Name: "bucket", Value: req.String("bucket")})
		}
		if !mcp {
			for _, name := range []string{"out", "dest-bucket"} {
				if v := req.String(name); v != "" {
					args = append(args, plugin.Arg{Name: name, Value: v})
				}
			}
		}
		return spelledCall(req, id, args...)
	}
}

// quotedKeyNote is what a write's description says of quotedKey.
const quotedKeyNote = "A key it would write that opens with a quotation mark is refused, since a list draws " +
	"another key that way."

// quotedKey refuses the key input names when it opens with a quotation mark,
// for a write that would create an object at it. It runs before anything is
// sent, a dry run included.
//
// **That spelling is how a list draws another key.** A key that does not read
// as itself is drawn in quotes, as a JSON string, and an agent shown only the
// cell copies it quotes and all. Written, a key opening with a quotation mark
// stands where such a copy lands: the call reads or overwrites it in place of
// the key the list drew, and keyDrawing's answer, which only a refusal gets,
// never comes. rta's own kv refuses the same keys for the same reason.
//
// Only the whole key, because keyDrawing reads only the whole key: a listing
// here draws a key whole, never a folder's entries by name.
//
// s3.bucket.upload is not held to it. It is a person's alone, refused to an
// agent, and it puts back what s3.bucket.download wrote, which is every key
// the bucket held, such a key included.
func quotedKey(req plugin.Request, input string) *view.Error {
	key := req.String(input)
	if !strings.HasPrefix(key, `"`) {
		return nil
	}
	return view.Errorf("s3.key.quoted", "%s opens with a quotation mark, which is how a list draws another key",
		plugin.ListedName(key)).
		WithHint("give a key that does not open with one — a list draws a key that does not read as itself in " +
			"quotes, as a JSON string, and a key copied off a list that way is that string, decoded").
		WithInput(input)
}
