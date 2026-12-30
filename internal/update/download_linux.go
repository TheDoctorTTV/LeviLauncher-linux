package update

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/liteldev/LeviLauncher/internal/eventsink"
	"github.com/liteldev/LeviLauncher/internal/fsx"
	"github.com/liteldev/LeviLauncher/internal/httpx"
)

// Download helpers for the AppImage and native binary updaters. Other
// platforms download through stagedDownload.

func verifyFileSHA256(path string, expected string) error {
	actual, err := calculateSHA256(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(actual), strings.TrimSpace(expected)) {
		return fmt.Errorf("sha256 mismatch: expected %s got %s", expected, actual)
	}
	return nil
}

func downloadUpdateAsset(ctx context.Context, urls []string, dest string) error {
	var lastErr error
	tmp := fsx.PartialPath(dest)
	for _, target := range urls {
		_ = os.Remove(tmp)
		req, cancel, err := newTimedRequest(ctx, http.MethodGet, target, updateDownloadTimeout)
		if err != nil {
			lastErr = err
			continue
		}
		if strings.HasSuffix(strings.ToLower(dest), ".zip") {
			req.Header.Set("Accept", "application/zip")
		} else {
			req.Header.Set("Accept", "application/octet-stream")
		}
		resp, err := httpx.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			cancel()
			lastErr = fmt.Errorf("HTTP %s", resp.Status)
			continue
		}
		eventsink.From(ctx).Emit(EventAppUpdateStatus, "downloading")
		f, ferr := os.Create(tmp)
		if ferr != nil {
			resp.Body.Close()
			cancel()
			lastErr = ferr
			continue
		}
		var downloaded int64
		total := resp.ContentLength
		buf := make([]byte, 32*1024)
		lastEmit := time.Now().Add(-time.Second)
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				wn, werr := f.Write(buf[:n])
				if werr != nil {
					ferr = werr
					break
				}
				downloaded += int64(wn)
				if time.Since(lastEmit) >= 250*time.Millisecond {
					eventsink.From(ctx).Emit(EventAppUpdateProgress, AppUpdateProgress{Phase: "download", Downloaded: downloaded, Total: total})
					lastEmit = time.Now()
				}
			}
			if rerr != nil {
				if rerr == io.EOF {
					break
				}
				ferr = rerr
				break
			}
		}
		// A chunked response has no Content-Length (-1); once the body is fully
		// read the size is known, so report a complete bar instead of an
		// unknown total.
		if ferr == nil && total <= 0 {
			total = downloaded
		}
		eventsink.From(ctx).Emit(EventAppUpdateProgress, AppUpdateProgress{Phase: "download", Downloaded: downloaded, Total: total})
		cerr := f.Close()
		resp.Body.Close()
		cancel()
		if ferr != nil || cerr != nil {
			_ = os.Remove(tmp)
			if ferr != nil {
				lastErr = ferr
			} else {
				lastErr = cerr
			}
			continue
		}
		if err := os.Rename(tmp, dest); err != nil {
			_ = os.Remove(tmp)
			lastErr = err
			continue
		}
		return nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("download failed")
	}
	return lastErr
}
