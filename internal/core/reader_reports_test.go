package core

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/bluenviron/mediamtx/internal/mediapb"
	"github.com/bluenviron/mediamtx/internal/test"
)

type cameraEvents struct {
	mediapb.UnimplementedMediaEventsServer
	states chan *mediapb.ReaderState
}

func (c *cameraEvents) ReportReaders(ctx context.Context, req *mediapb.ReaderState) (*mediapb.ReportResult, error) {
	select {
	case c.states <- req:
		return &mediapb.ReportResult{}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestCameraGRPCReaders(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	events := &cameraEvents{states: make(chan *mediapb.ReaderState, 16)}
	server := grpc.NewServer()
	mediapb.RegisterMediaEventsServer(server, events)
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()

	p, ok := newInstance(t, "cameraGRPCAddress: "+listener.Addr().String()+"\n"+
		"rtspTransports: [tcp]\nrtmp: no\nhls: no\nwebrtc: no\nsrt: no\nmoq: no\nws: yes\npaths:\n  camera/001:\n")
	require.True(t, ok)
	defer p.Close()
	pub := &gortsplib.Client{}
	require.NoError(t, pub.StartRecording("rtsp://127.0.0.1:8554/camera/001",
		&description.Session{Medias: []*description.Media{test.UniqueMediaH264()}}))
	defer pub.Close()
	check := func(count uint32, key bool) {
		t.Helper()
		select {
		case state := <-events.states:
			require.Equal(t, "camera/001", state.Path)
			require.Equal(t, count, state.Readers)
			require.Equal(t, key, state.RequestKeyFrame)
		case <-time.After(7 * time.Second):
			t.Fatal("等待观看人数上报超时")
		}
	}
	connect := func() *websocket.Conn {
		conn, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:8894/camera/001", nil)
		require.NoError(t, err)
		return conn
	}
	first := connect()
	defer first.Close()
	check(1, true)
	second := connect()
	defer second.Close()
	check(2, true)
	require.NoError(t, first.Close())
	check(1, false)
	check(1, false)
	require.NoError(t, second.Close())
	check(0, false)
}
