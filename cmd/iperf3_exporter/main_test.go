// SPDX-License-Identifier: MIT
package main

import (
	"context"
	"testing"
	"time"
)

func TestInterruptedStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := serve(ctx, nil, time.Second); err != nil {
		t.Fatal(err)
	}
}
