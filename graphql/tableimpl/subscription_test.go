package tableimpl

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
)

func TestEventStreamReceive(t *testing.T) {
	type key struct{}
	caller := t.Context()
	event := context.WithValue(caller, key{}, "event")
	ch := make(chan graphql.Event[*int], 2)
	ch <- graphql.Event[*int]{Context: event}
	ch <- graphql.Event[*int]{Value: new(17)}
	close(ch)
	recv, ok := EventStreamOf[*int]().recv((<-chan graphql.Event[*int])(ch))
	require.True(t, ok)
	ctx, v, ok := recv(caller)
	require.True(t, ok)
	require.Same(t, event, ctx)
	require.Nil(t, v)
	ctx, v, ok = recv(caller)
	require.True(t, ok)
	require.Same(t, caller, ctx)
	require.Equal(t, new(17), v)
	ctx, _, ok = recv(caller)
	require.False(t, ok)
	require.Same(t, caller, ctx)
}

func TestStreamCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	// No sender is ready, so cancellation is the only eligible select arm.
	for _, tc := range []struct {
		stream  *Stream
		channel any
	}{
		{StreamOf[int](), (<-chan int)(make(chan int))},
		{EventStreamOf[int](), (<-chan graphql.Event[int])(make(chan graphql.Event[int]))},
	} {
		recv, ok := tc.stream.recv(tc.channel)
		require.True(t, ok)
		got, _, ok := recv(ctx)
		require.False(t, ok)
		require.Same(t, ctx, got)
	}
}

func TestNilChannel(t *testing.T) {
	for _, tc := range []struct {
		stream  *Stream
		channel any
	}{
		{StreamOf[int](), (<-chan int)(nil)},
		{EventStreamOf[int](), (<-chan graphql.Event[int])(nil)},
	} {
		recv, ok := tc.stream.recv(tc.channel)
		require.True(t, ok)
		require.Nil(t, recv, "receiving from a nil channel would block forever")
	}
}
