package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql/runtime/cmd/gqlgencheck/testdata/eventchecks"
)

func TestEventSubscriptionChecks(t *testing.T) {
	messages, _ := analyze(t, "eventchecks")
	const mismatch = "subscription context mismatch for Subscription.ticks"
	require.Equal(t, []string{mismatch, mismatch, "Subscription.ticks result (Int!) expects int, got string"}, messages)
	require.PanicsWithValue(t, "runtime: "+mismatch, eventchecks.MissingMarker)
	require.PanicsWithValue(t, "runtime: "+mismatch, eventchecks.MissingEvent)
	require.PanicsWithValue(t, "runtime: invalid result for Subscription.ticks", eventchecks.WrongResult)
}
