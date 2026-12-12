package pages

import (
	"context"
	"fmt"
	"io"
	"sync"

	"ankra/internal/client"

	"github.com/dustin/go-humanize"
)

// API is the slice of the Ankra API client a deploy uses.
type API interface {
	CreatePagesSite(ctx context.Context, name string) (*client.PagesSite, error)
	DeployPagesArchive(ctx context.Context, siteName string, alias string, archive []byte) (*client.PagesDeployment, error)
	CreatePagesDeployment(ctx context.Context, siteName string, request client.PagesDeploymentRequest) (*client.PagesCreatedDeployment, error)
	FinalizePagesDeployment(ctx context.Context, siteName string, deploymentID string) (*client.PagesDeployment, error)
}

// Uploader stores one file through a presigned upload.
type Uploader interface {
	UploadPagesFile(ctx context.Context, upload client.PagesUpload, body io.ReadSeeker) error
}

// The two ways a deploy reaches the platform.
const (
	// MethodArchive is one request carrying a gzipped tar of the site.
	MethodArchive = "archive"
	// MethodManifest declares every file by hash and uploads only the ones
	// the organisation does not hold yet.
	MethodManifest = "manifest"
)

// DefaultUploadConcurrency is how many files a manifest deploy uploads at
// once, and how many connections the uploader keeps open to the object
// store. Each presigned PUT waits about 0.2 to 0.3 s on the store whatever its
// size, so a site of many small files is bound by these rounds: 291 new files
// took 13 to 16 s to upload 4 at a time and about 6 s 16 at a time
// (ankra-pwj130.73). At 32 the store answered each PUT slower and the
// uploads took no less, so the bound stays here; it also matches the reads
// the platform's finalize runs at once.
const DefaultUploadConcurrency = 16

// Options says where a bundle goes.
type Options struct {
	Site string
	// Alias is the alias the deployment goes live under; empty means
	// production.
	Alias string
	// Limits defaults to DefaultLimits.
	Limits Limits
	// UploadConcurrency defaults to DefaultUploadConcurrency.
	UploadConcurrency int
	// Progress receives a line for each step a person may wait on; nil
	// discards them.
	Progress io.Writer
}

// Result is a finished deploy.
type Result struct {
	Deployment client.PagesDeployment
	// Method is MethodArchive or MethodManifest.
	Method string
	// CreatedSite is true when the deploy created the site first.
	CreatedSite bool
	// ArchiveBytes is the size of the one-request body.
	ArchiveBytes int
	// UploadedFiles and UploadedBytes count what a manifest deploy uploaded;
	// the rest the organisation already held.
	UploadedFiles int
	UploadedBytes int64
}

// Deploy sends the bundle to the site and answers the live deployment. A
// site that does not exist yet is created, and the deploy sent again.
func Deploy(ctx context.Context, api API, uploader Uploader, bundle *Bundle, options Options) (*Result, error) {
	options.Limits = options.Limits.orDefault()
	if options.UploadConcurrency < 1 {
		options.UploadConcurrency = DefaultUploadConcurrency
	}
	progress := options.Progress
	if progress == nil {
		progress = io.Discard
	}
	archive, fits, archiveError := buildArchive(bundle, options.Limits)
	if archiveError != nil {
		return nil, archiveError
	}
	result := &Result{}
	send := func() (*client.PagesDeployment, error) {
		if fits {
			result.Method, result.ArchiveBytes = MethodArchive, len(archive)
			return api.DeployPagesArchive(ctx, options.Site, options.Alias, archive)
		}
		result.Method = MethodManifest
		return deployManifest(ctx, api, uploader, bundle, options, progress, result)
	}
	deployment, sendError := send()
	if client.IsPagesError(sendError, client.PagesCodeSiteNotFound) {
		_, createError := api.CreatePagesSite(ctx, options.Site)
		switch {
		case createError == nil:
			result.CreatedSite = true
			_, _ = fmt.Fprintf(progress, "Created site %s.\n", options.Site)
		case client.IsPagesError(createError, client.PagesCodeSiteNameTaken):
			// Taken by a deploy of this organisation that created it a moment
			// ago, or by another organisation: sending again tells which.
		default:
			return nil, createError
		}
		deployment, sendError = send()
		if createError != nil && client.IsPagesError(sendError, client.PagesCodeSiteNotFound) {
			return nil, createError
		}
	}
	if sendError != nil {
		return nil, sendError
	}
	result.Deployment = *deployment
	return result, nil
}

// deployManifest declares every file, uploads the ones the platform asks
// for, and finalizes. When the finalize still misses uploads it uploads
// those once more, through the URLs it already holds, and finalizes again.
func deployManifest(ctx context.Context, api API, uploader Uploader, bundle *Bundle, options Options, progress io.Writer,
	result *Result) (*client.PagesDeployment, error) {
	manifest := make([]client.PagesManifestFile, 0, len(bundle.Files))
	filesByHash := make(map[string]File, len(bundle.Files))
	for _, file := range bundle.Files {
		manifest = append(manifest, client.PagesManifestFile{Path: file.Path, SHA256: file.SHA256, SizeBytes: file.SizeBytes})
		if _, isKnown := filesByHash[file.SHA256]; !isKnown {
			filesByHash[file.SHA256] = file
		}
	}
	created, createError := api.CreatePagesDeployment(ctx, options.Site,
		client.PagesDeploymentRequest{Files: manifest, Alias: options.Alias})
	if createError != nil {
		return nil, createError
	}
	if len(created.Uploads) == 0 {
		return &created.Deployment, nil
	}
	uploadsByHash := make(map[string]client.PagesUpload, len(created.Uploads))
	var uploadBytes int64
	for _, upload := range created.Uploads {
		file, isOurs := filesByHash[upload.SHA256]
		if !isOurs || file.SizeBytes != upload.SizeBytes {
			return nil, fmt.Errorf("the platform asked for a file this deploy does not hold (sha256 %s, %d bytes): deploy again",
				upload.SHA256, upload.SizeBytes)
		}
		uploadsByHash[upload.SHA256] = upload
		uploadBytes += upload.SizeBytes
	}
	_, _ = fmt.Fprintf(progress, "Uploading %d of %d files (%s); the organisation already holds the rest.\n",
		len(created.Uploads), len(bundle.Files), humanize.IBytes(uint64(uploadBytes)))
	if uploadError := uploadAll(ctx, uploader, created.Uploads, filesByHash, options.UploadConcurrency); uploadError != nil {
		return nil, uploadError
	}
	result.UploadedFiles, result.UploadedBytes = len(created.Uploads), uploadBytes

	deployment, finalizeError := api.FinalizePagesDeployment(ctx, options.Site, created.Deployment.ID)
	missingError, isMissing := client.AsPagesError(finalizeError)
	if !isMissing || missingError.Code != client.PagesCodeUploadsMissing {
		return deployment, finalizeError
	}
	retries := make([]client.PagesUpload, 0, len(missingError.MissingSHA256))
	for _, hash := range missingError.MissingSHA256 {
		upload, isAsked := uploadsByHash[hash]
		if !isAsked {
			return nil, fmt.Errorf("the platform is missing a file it never asked this deploy to upload (sha256 %s): deploy again: %w",
				hash, finalizeError)
		}
		retries = append(retries, upload)
	}
	if len(retries) == 0 {
		return nil, finalizeError
	}
	_, _ = fmt.Fprintf(progress, "The platform did not receive %d file(s); uploading them again.\n", len(retries))
	if uploadError := uploadAll(ctx, uploader, retries, filesByHash, options.UploadConcurrency); uploadError != nil {
		return nil, uploadError
	}
	return api.FinalizePagesDeployment(ctx, options.Site, created.Deployment.ID)
}

// uploadAll runs the uploads, at most concurrency at a time, and answers the
// first failure; the uploads still running are cancelled.
func uploadAll(ctx context.Context, uploader Uploader, uploads []client.PagesUpload, filesByHash map[string]File,
	concurrency int) error {
	uploadContext, cancel := context.WithCancel(ctx)
	defer cancel()
	slots := make(chan struct{}, concurrency)
	var waitGroup sync.WaitGroup
	// firstErrorMutex guards firstError.
	var firstErrorMutex sync.Mutex
	var firstError error
	for _, upload := range uploads {
		select {
		case slots <- struct{}{}:
		case <-uploadContext.Done():
		}
		if uploadContext.Err() != nil {
			break
		}
		file := filesByHash[upload.SHA256]
		waitGroup.Go(func() {
			defer func() { <-slots }()
			if uploadError := uploadOne(uploadContext, uploader, upload, file); uploadError != nil {
				firstErrorMutex.Lock()
				if firstError == nil {
					firstError = uploadError
					cancel()
				}
				firstErrorMutex.Unlock()
			}
		})
	}
	waitGroup.Wait()
	if firstError != nil {
		return firstError
	}
	return ctx.Err()
}

func uploadOne(ctx context.Context, uploader Uploader, upload client.PagesUpload, file File) error {
	body, openError := file.open()
	if openError != nil {
		return fmt.Errorf("read %q: %w", file.Path, openError)
	}
	defer func() { _ = body.Close() }()
	if uploadError := uploader.UploadPagesFile(ctx, upload, body); uploadError != nil {
		return fmt.Errorf("upload %q: %w", file.Path, uploadError)
	}
	return nil
}
