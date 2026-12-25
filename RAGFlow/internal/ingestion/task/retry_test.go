package task

import (
	"context"
	"testing"
	"time"
)

func TestRetryRequestIsDeliveryLocal(t *testing.T) {
	first, second := WithRetryState(context.Background()), WithRetryState(context.Background())
	RequestRetry(first, 5*time.Minute)
	if RetryDelay(first) != 5*time.Minute || RetryDelay(second) != 0 {
		t.Fatal("retry request crossed deliveries")
	}
	RequestRetry(context.Background(), time.Minute)
}
