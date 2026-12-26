// Package update checks and installs stable kibo releases from GitHub.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"

	"golang.org/x/mod/semver"
)

const (
	repo           = "felinics/kibotos-sdk"
	latestURL      = "https://api.github.com/repos/" + repo + "/releases/latest"
	releasesURL    = "https://github.com/" + repo + "/releases/download/"
	maxArchiveSize = 64 << 20
)

// Use a separate HTTP client: the Kibotos URL, credentials and session cookies
// must never be sent to the release host.
type Client struct {
	Transport http.RoundTripper
}

type Release struct {
	Version   string
	Available bool
	digest    string
}

func versionTag(version string) string {
	if strings.HasPrefix(version, "v") {
		return version
	}
	return "v" + version
}

func Stable(version string) bool {
	tag := versionTag(version)
	return semver.Canonical(tag) == tag && semver.Prerelease(tag) == ""
}

// Check only fetches metadata. Do not trust URLs from the response.
func (c Client) Check(ctx context.Context, current string) (Release, error) {
	tag := versionTag(current)
	if !semver.IsValid(tag) {
		return Release{}, fmt.Errorf("cannot compare this build's version %q", current)
	}
	raw, err := c.get(ctx, latestURL, 2<<20)
	if err != nil {
		return Release{}, fmt.Errorf("check latest kibo release: %w", err)
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err = json.Unmarshal(raw, &release); err != nil || release.Draft || release.Prerelease || !strings.HasPrefix(release.Tag, "v") || !Stable(release.Tag) {
		return Release{}, errors.New("GitHub returned an invalid stable kibo release")
	}
	r := Release{Version: strings.TrimPrefix(release.Tag, "v"), Available: semver.Compare(release.Tag, tag) > 0}
	name, _ := archiveName(r.Version, runtime.GOOS, runtime.GOARCH)
	for _, a := range release.Assets {
		if a.Name == name {
			r.digest = a.Digest
			break
		}
	}
	return r, nil
}

func archiveName(version, goos, arch string) (string, error) {
	if (arch != "amd64" && arch != "arm64") || (goos != "linux" && goos != "darwin" && goos != "windows") {
		return "", fmt.Errorf("no kibo release for %s/%s", goos, arch)
	}
	suffix := ".tar.gz"
	if goos == "windows" {
		suffix = ".zip"
	}
	return fmt.Sprintf("kibo_%s_%s_%s%s", version, goos, arch, suffix), nil
}

func (c Client) get(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "kibo-updater")
	client := http.Client{
		Transport: c.Transport,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if next.URL.Scheme != "https" || len(via) >= 8 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		// Redirect URLs can contain temporary download credentials.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("unable to reach GitHub Releases")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read GitHub response: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, errors.New("GitHub response exceeds size limit")
	}
	return data, nil
}

func (c Client) download(ctx context.Context, r Release) ([]byte, error) {
	if !r.Available || !Stable(r.Version) {
		return nil, errors.New("no newer stable kibo release selected")
	}
	name, err := archiveName(r.Version, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	base := releasesURL + "v" + r.Version + "/"
	sums, err := c.get(ctx, base+"SHA256SUMS", 1<<20)
	if err != nil {
		return nil, fmt.Errorf("download SHA256SUMS: %w", err)
	}
	want, err := checksum(sums, name)
	if err != nil {
		return nil, err
	}
	if r.digest != "" && !strings.EqualFold(r.digest, "sha256:"+want) {
		return nil, fmt.Errorf("release digest does not match SHA256SUMS for %s", name)
	}
	data, err := c.get(ctx, base+name, maxArchiveSize)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", name, err)
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != want {
		return nil, fmt.Errorf("SHA-256 mismatch for %s", name)
	}
	return data, nil
}

func checksum(sums []byte, name string) (string, error) {
	var found string
	for line := range strings.SplitSeq(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != name {
			continue
		}
		hash, err := hex.DecodeString(fields[0])
		if err != nil || len(hash) != sha256.Size || found != "" {
			return "", fmt.Errorf("invalid or duplicate SHA256SUMS entry for %s", name)
		}
		found = strings.ToLower(fields[0])
	}
	if found == "" {
		return "", fmt.Errorf("SHA256SUMS does not list %s", name)
	}
	return found, nil
}
