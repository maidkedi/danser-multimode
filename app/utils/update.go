package utils

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/wieku/danser-go/build"
)

const updateRepoAPI = "https://api.github.com/repos/maidkedi/danser-multimode/releases?per_page=5"

type ReleaseInfo struct {
	URL      string
	Tag      string
	AssetURL string
}

// GetLatestReleaseFromGitHub queries GitHub releases (including prereleases)
// for maidkedi/danser-multimode and returns the latest non-draft release.
func GetLatestReleaseFromGitHub() (ReleaseInfo, error) {
	request, err := http.NewRequest(http.MethodGet, updateRepoAPI, nil)
	if err != nil {
		return ReleaseInfo{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "danser-multimode/"+build.VERSION)

	client := &http.Client{Timeout: 15 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return ReleaseInfo{}, err
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode != http.StatusOK {
		return ReleaseInfo{}, fmt.Errorf("github api returned HTTP %d", response.StatusCode)
	}

	var releases []struct {
		URL    string `json:"html_url"`
		Tag    string `json:"tag_name"`
		Draft  bool   `json:"draft"`
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}

	if err := json.NewDecoder(response.Body).Decode(&releases); err != nil {
		return ReleaseInfo{}, err
	}

	for _, rel := range releases {
		if rel.Draft || rel.Tag == "" {
			continue
		}
		info := ReleaseInfo{
			URL: rel.URL,
			Tag: rel.Tag,
		}
		for _, a := range rel.Assets {
			lower := strings.ToLower(a.Name)
			if strings.HasSuffix(lower, ".zip") && (runtime.GOOS != "windows" || strings.Contains(lower, "win")) {
				info.AssetURL = a.BrowserDownloadURL
				break
			}
		}
		return info, nil
	}

	return ReleaseInfo{}, fmt.Errorf("no releases found")
}

// GetLatestVersionFromGitHub returns html_url and tag_name of the latest release.
func GetLatestVersionFromGitHub() (url string, tag string, err error) {
	info, err := GetLatestReleaseFromGitHub()
	if err != nil {
		return "", "", err
	}
	return info.URL, info.Tag, nil
}

// TransformVersion converts semver/prerelease tags into a comparable uint64:
//   - v0.1.0-alpha.3 < v0.1.0-alpha.4 < v0.1.0-beta.1 < v0.1.0-rc.1 < v0.1.0
//   - 0.6.7-s12 < 0.6.7
func TransformVersion(version string) uint64 {
	v := strings.TrimSpace(version)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")

	parts := strings.SplitN(v, "-", 2)
	core := strings.TrimSuffix(parts[0], "b")
	dots := strings.Split(core, ".")

	var major, minor, patch uint64
	if len(dots) > 0 {
		major, _ = strconv.ParseUint(dots[0], 10, 64)
	}
	if len(dots) > 1 {
		minor, _ = strconv.ParseUint(dots[1], 10, 64)
	}
	if len(dots) > 2 {
		patch, _ = strconv.ParseUint(dots[2], 10, 64)
	}

	// Pre-release weight (0..9999): final release = 9999.
	preWeight := uint64(9999)
	if len(parts) > 1 && parts[1] != "" && !strings.HasPrefix(parts[1], "dev") {
		pre := strings.ToLower(parts[1])
		extractNum := func(s string) uint64 {
			digits := strings.Map(func(r rune) rune {
				if r >= '0' && r <= '9' {
					return r
				}
				return -1
			}, s)
			n, _ := strconv.ParseUint(digits, 10, 64)
			if n > 999 {
				n = 999
			}
			return n
		}
		switch {
		case strings.HasPrefix(pre, "alpha"):
			preWeight = 1000 + extractNum(pre)
		case strings.HasPrefix(pre, "beta"):
			preWeight = 2000 + extractNum(pre)
		case strings.HasPrefix(pre, "rc"):
			preWeight = 3000 + extractNum(pre)
		case strings.HasPrefix(pre, "s"):
			preWeight = extractNum(pre)
		default:
			preWeight = 500 + extractNum(pre)
		}
	}

	return ((major*10000+minor)*10000+patch)*10000 + preWeight
}

type UpdateStatus int

const (
	Failed = UpdateStatus(iota)
	Ignored
	UpToDate
	Snapshot
	UpdateAvailable
)

func CheckForUpdate() (UpdateStatus, string, error) {
	status, info, err := CheckForUpdateRelease()
	return status, info.URL, err
}

func CheckForUpdateRelease() (UpdateStatus, ReleaseInfo, error) {
	if build.Stream != "Release" || strings.Contains(build.VERSION, "dev") {
		return Ignored, ReleaseInfo{}, nil
	}

	log.Println("Checking GitHub for a new version of danser-multimode...")

	info, err := GetLatestReleaseFromGitHub()
	if err != nil {
		return Failed, ReleaseInfo{}, err
	}

	githubVersion := TransformVersion(info.Tag)
	exeVersion := TransformVersion(build.VERSION)

	if exeVersion >= githubVersion {
		if strings.Contains(build.VERSION, "snapshot") {
			return Snapshot, ReleaseInfo{URL: "https://github.com/maidkedi/danser-multimode/releases", Tag: info.Tag}, nil
		}
		return UpToDate, info, nil
	}

	return UpdateAvailable, info, nil
}

// CleanupOldUpdateFiles removes leftover *.old files from a previous self-update.
func CleanupOldUpdateFiles(installDir string) {
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".old") {
			_ = os.Remove(filepath.Join(installDir, e.Name()))
		}
	}
}

// DownloadAndApplyUpdate downloads a release zip asset and extracts it into
// installDir, renaming any locked/running files to *.old before replacing them.
func DownloadAndApplyUpdate(assetURL, installDir string) error {
	if assetURL == "" {
		return fmt.Errorf("no downloadable update archive found in release")
	}

	client := &http.Client{Timeout: 10 * time.Minute}
	req, err := http.NewRequest(http.MethodGet, assetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "danser-multimode/"+build.VERSION)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed with HTTP %d", resp.StatusCode)
	}

	tmpZip, err := os.CreateTemp("", "danser-update-*.zip")
	if err != nil {
		return err
	}
	tmpPath := tmpZip.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if _, err := io.Copy(tmpZip, resp.Body); err != nil {
		_ = tmpZip.Close()
		return err
	}
	if err := tmpZip.Close(); err != nil {
		return err
	}

	zr, err := zip.OpenReader(tmpPath)
	if err != nil {
		return err
	}
	defer func() {
		_ = zr.Close()
	}()

	cleanBase := filepath.Clean(installDir) + string(os.PathSeparator)

	for _, f := range zr.File {
		dstPath := filepath.Join(installDir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(filepath.Clean(dstPath), cleanBase) {
			continue // guard against zip-slip
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dstPath, 0o755); err != nil {
				return err
			}
			continue
		}

		// Skip overwriting ffmpeg.exe if already present with identical size.
		if strings.EqualFold(filepath.Base(dstPath), "ffmpeg.exe") {
			if st, err := os.Stat(dstPath); err == nil && uint64(st.Size()) == f.UncompressedSize64 {
				continue
			}
		}

		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}

		if err := replaceFileFromZip(f, dstPath); err != nil {
			return fmt.Errorf("failed updating %s: %w", f.Name, err)
		}
	}

	return nil
}

func replaceFileFromZip(f *zip.File, dstPath string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer func() {
		_ = rc.Close()
	}()

	tmpDst := dstPath + ".new"
	out, err := os.OpenFile(tmpDst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpDst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}

	oldPath := dstPath + ".old"
	_ = os.Remove(oldPath)
	if _, err := os.Stat(dstPath); err == nil {
		if err := os.Rename(dstPath, oldPath); err != nil {
			_ = os.Remove(tmpDst)
			return err
		}
	}

	if err := os.Rename(tmpDst, dstPath); err != nil {
		// Roll back if final rename failed.
		_ = os.Rename(oldPath, dstPath)
		_ = os.Remove(tmpDst)
		return err
	}

	_ = os.Remove(oldPath)
	return nil
}
