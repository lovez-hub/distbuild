package api

import (
	"context"
	"strings"

	"go.uber.org/zap"
)

type HeartbeatClient struct{ rpcClient }

func NewHeartbeatClient(l *zap.Logger, endpoint string) *HeartbeatClient {
	return &HeartbeatClient{rpcClient{log: l, endpoint: strings.TrimRight(endpoint, "/")}}
}

func (c *HeartbeatClient) Heartbeat(ctx context.Context, req *HeartbeatRequest) (*HeartbeatResponse, error) {
	var rsp HeartbeatResponse
	if err := c.call(ctx, "/heartbeat", req, &rsp); err != nil {
		return nil, err
	}
	return &rsp, nil
}
