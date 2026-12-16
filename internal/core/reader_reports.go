package core

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/bluenviron/mediamtx/internal/defs"
	"github.com/bluenviron/mediamtx/internal/logger"
	"github.com/bluenviron/mediamtx/internal/mediapb"
)

func cameraConnection(address string) (*grpc.ClientConn, error) {
	if address == "" {
		return nil, nil
	}
	if _, _, err := net.SplitHostPort(address); err != nil {
		return nil, fmt.Errorf("cameraGRPCAddress 必须为主机:端口: %w", err)
	}
	return grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
}

type readerReports struct {
	mu       sync.Mutex
	readers  uint32
	keyFrame bool
	changed  chan struct{}
}

func (pa *path) startReaderReports(conn *grpc.ClientConn) {
	pa.reports = &readerReports{changed: make(chan struct{}, 1)}
	pa.wg.Add(1)
	go pa.reportReaders(mediapb.NewMediaEventsClient(conn))
}

// ReaderStarted 只计入真正开始播放的会话，跳过协商中的连接和内部 HLS 复用器。
func (pa *path) ReaderStarted(kind defs.APIPathReaderType) func() {
	r := pa.reports
	if r == nil {
		return nil
	}
	r.mu.Lock()
	r.readers++
	if kind == defs.APIPathReaderTypeWebRTCSession || kind == defs.APIPathReaderTypeWSSession {
		r.keyFrame = true
	}
	r.mu.Unlock()
	r.signal()
	return sync.OnceFunc(func() {
		r.mu.Lock()
		r.readers--
		r.mu.Unlock()
		r.signal()
	})
}

func (r *readerReports) signal() {
	select {
	case r.changed <- struct{}{}:
	default:
	}
}

// 每条路径串行发送最新人数，网络阻塞不会拖慢播放器建连和断开。
func (pa *path) reportReaders(client mediapb.MediaEventsClient) {
	defer pa.wg.Done()
	r := pa.reports
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var retry bool
	for {
		select {
		case <-pa.ctx.Done():
			return
		case <-r.changed:
		case <-ticker.C:
			r.mu.Lock()
			idle := r.readers == 0
			r.mu.Unlock()
			if idle && !retry {
				continue
			}
		}
		r.mu.Lock()
		state := &mediapb.ReaderState{Path: pa.name, Readers: r.readers, RequestKeyFrame: r.readers > 0 && r.keyFrame}
		r.keyFrame = false
		r.mu.Unlock()
		ctx, cancel := context.WithTimeout(pa.ctx, 3*time.Second)
		_, err := client.ReportReaders(ctx, state)
		cancel()
		if err != nil && pa.ctx.Err() == nil {
			if !retry {
				pa.Log(logger.Warn, "向摄像头服务上报观看人数失败，将重试: %v", err)
			}
			if state.RequestKeyFrame {
				r.mu.Lock()
				r.keyFrame = r.readers > 0
				r.mu.Unlock()
			}
		}
		retry = err != nil
	}
}
