// Package toolerr holds the stable error codes video-studio-mcp's tools
// return, for a client to branch on. The error itself is nlink-jp/mcptool's
// (ADR-0012): {code, message, details}.
package toolerr

import "github.com/nlink-jp/mcptool"

const (
	CodeInvalidArguments   = mcptool.CodeInvalidArguments
	CodeMissingArgument    = mcptool.CodeMissingArgument
	CodeInvalidWorkspaceID = "invalid_workspace_id"
	CodePathNotAllowed     = "path_not_allowed"

	// Work directory, per organization ADR-021. Split out of path_not_allowed
	// so a caller can tell "you did not pass one" from "it is not there" from
	// "this server refuses to write there".
	CodeWorkDirRequired    = "work_dir_required"
	CodeWorkDirInvalid     = "work_dir_invalid"
	CodeWorkDirNotFound    = "work_dir_not_found"
	CodeWorkDirNotWritable = "work_dir_not_writable"
	CodeWorkDirDenied      = "work_dir_denied"
	CodeInvalidManifest    = "invalid_manifest"
	CodeManifestIncomplete = "manifest_incomplete"
	CodeProbeFailed        = "probe_failed"
	CodeCaptionFailed      = "caption_failed"
	CodeFFmpegFailed       = "ffmpeg_failed"
	CodeFFmpegNotFound     = "ffmpeg_not_found"
	CodeJobNotFound        = "job_not_found"
	CodeRenderFailed       = "render_failed"
	CodeWorkspaceFailed    = "workspace_failed"
	// The job manager refused a render: too many are live, or the server is
	// on its way out (ADR-0012).
	CodeTooManyJobs  = "too_many_jobs"
	CodeShuttingDown = "shutting_down"
)
