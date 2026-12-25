package bots

import "context"

type runtimeKeyContext struct{}

func withRuntimeKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, runtimeKeyContext{}, key)
}

func runtimeKeyFrom(ctx context.Context) string {
	key, _ := ctx.Value(runtimeKeyContext{}).(string)
	return key
}
