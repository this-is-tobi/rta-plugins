package main

import (
	"context"

	"github.com/minio/minio-go/v7"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// drawnKeyHint is the call on the key that key is a list's drawing of, as
// retry spells it, when an object is at that key — or "" when key is no
// drawing, or the drawing of a key nothing is at either.
//
// An agent is shown a key only as its cell, and the cell of a key that does
// not read as itself is the key in quotes, as a JSON string
// (plugin.ListedName). Copied as it reads rather than decoded, it is a call on
// the quotes and the escapes as text, which no object is at: a read was
// refused with the listing the agent had copied the cell from, and a removal
// answered "nothing removed" while the object it meant stayed. The call is
// spelled whole, on the key, as the caller's surface makes it, because that is
// the spelling an agent copies without having to decode anything, and in the
// words kv uses for its own keys. The object is looked for before it is
// offered, so a drawing of a key nothing is at is answered as it always was;
// a look the credentials are refused offers nothing either.
func drawnKeyHint(ctx context.Context, client *minio.Client, bucket, key string, retry func(key string) string) string {
	name, ok := plugin.ReadListedName(key)
	if !ok || name == key {
		return ""
	}
	if _, err := client.StatObject(ctx, bucket, name, minio.StatObjectOptions{}); err != nil {
		return ""
	}
	return retry(name) + " names it — a list draws a key that does not read as itself in quotes, as a JSON " +
		"string, and this is that drawing: the key is the string decoded"
}

// onDrawnKey is fn, with a refusal that no object is at the call's own key
// handed the call on the key that one is the drawing of (drawnKeyHint), in
// place of the listing it offered. Only a refusal about the key input: a
// download's NoSuchKey may name a key its listing found, and that is no
// drawing anybody copied.
func onDrawnKey(req plugin.Request, retry func(key string) string,
	fn func(context.Context, *minio.Client) (view.View, error)) func(context.Context, *minio.Client) (view.View, error) {
	return func(ctx context.Context, client *minio.Client) (view.View, error) {
		v, err := fn(ctx, client)
		verr := view.AsError(err, "")
		if verr == nil || verr.Code != "s3.object.notfound" || verr.Input != "key" {
			return v, err
		}
		if hint := drawnKeyHint(ctx, client, req.String("bucket"), req.String("key"), retry); hint != "" {
			return nil, verr.WithHint(hint)
		}
		return v, err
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
		return nextCall(req, id, args...)
	}
}
