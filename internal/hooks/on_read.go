package hooks

import (
	"net/url"

	"github.com/bluenviron/mediamtx/internal/defs"
	"github.com/bluenviron/mediamtx/internal/externalcmd"
	"github.com/bluenviron/mediamtx/internal/logger"
)

// OnReadParams are the parameters of OnRead.
type OnReadParams struct {
	Logger          logger.Writer
	ExternalCmdPool *externalcmd.Pool
	Path            defs.Path
	Reader          defs.APIPathReader
	Query           string
}

// OnRead is the OnRead hook.
func OnRead(params OnReadParams) func() {
	var stopReport func()
	if reporter, ok := params.Path.(interface {
		ReaderStarted(defs.APIPathReaderType) func()
	}); ok {
		stopReport = reporter.ReaderStarted(params.Reader.Type)
	}
	conf := params.Path.SafeConf()
	var env externalcmd.Environment
	var onReadCmd *externalcmd.Cmd

	if conf.RunOnRead != "" || conf.RunOnUnread != "" {
		env = params.Path.ExternalCmdEnv()
		desc := params.Reader
		env["MTX_QUERY"] = url.QueryEscape(params.Query)
		env["MTX_READER_TYPE"] = string(desc.Type)
		env["MTX_READER_ID"] = desc.ID
	}

	if conf.RunOnRead != "" {
		onReadCmd = &externalcmd.Cmd{
			Label:   "runOnRead",
			Parent:  params.Logger,
			Pool:    params.ExternalCmdPool,
			Cmdstr:  conf.RunOnRead,
			Restart: conf.RunOnReadRestart,
			Env:     env,
		}
		onReadCmd.Start()
	}

	return func() {
		if stopReport != nil {
			stopReport()
		}
		if onReadCmd != nil {
			onReadCmd.Close("")
		}

		if conf.RunOnUnread != "" {
			cmd := &externalcmd.Cmd{
				Label:   "runOnUnread",
				Parent:  params.Logger,
				Pool:    params.ExternalCmdPool,
				Cmdstr:  conf.RunOnUnread,
				Restart: false,
				Env:     env,
			}
			cmd.Start()
		}
	}
}
