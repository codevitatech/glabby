package gitlabtest

import (
	"context"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab"
	"gitlab.com/codevita-solutions/glabby/internal/model"
)

// ProjectCIConfigPath records the call and runs ProjectCIConfigPathFn when set.
func (f *Fake) ProjectCIConfigPath(ctx context.Context, project string) (string, error) {
	f.record("ProjectCIConfigPath")
	if f.ProjectCIConfigPathFn == nil {
		return "", nil
	}
	return f.ProjectCIConfigPathFn(ctx, project)
}

// RepositoryFile records the call and runs RepositoryFileFn when set.
func (f *Fake) RepositoryFile(ctx context.Context, project, path, ref string, limit int64) ([]byte, error) {
	f.record("RepositoryFile")
	if f.RepositoryFileFn == nil {
		return nil, nil
	}
	return f.RepositoryFileFn(ctx, project, path, ref, limit)
}

// CommitChangedFiles records the call and runs CommitChangedFilesFn when set.
func (f *Fake) CommitChangedFiles(ctx context.Context, project, sha string) ([]string, error) {
	f.record("CommitChangedFiles")
	if f.CommitChangedFilesFn == nil {
		return nil, nil
	}
	return f.CommitChangedFilesFn(ctx, project, sha)
}

// ListJobArtifacts records the call and runs ListJobArtifactsFn when set.
func (f *Fake) ListJobArtifacts(ctx context.Context, project string, jobID int) ([]model.Artifact, error) {
	f.record("ListJobArtifacts")
	if f.ListJobArtifactsFn == nil {
		return nil, nil
	}
	return f.ListJobArtifactsFn(ctx, project, jobID)
}

// DownloadArtifact records the call and runs DownloadArtifactFn when set.
func (f *Fake) DownloadArtifact(ctx context.Context, project string, jobID int, a model.Artifact, limit int64) (gitlab.ArtifactStream, error) {
	f.record("DownloadArtifact")
	if f.DownloadArtifactFn == nil {
		return gitlab.ArtifactStream{}, nil
	}
	return f.DownloadArtifactFn(ctx, project, jobID, a, limit)
}

// ListPackages records the call and runs ListPackagesFn when set.
func (f *Fake) ListPackages(ctx context.Context, s model.Scope, opt gitlab.ListPackagesOptions) (model.Page[model.Package], error) {
	f.record("ListPackages")
	if f.ListPackagesFn == nil {
		return model.Page[model.Package]{}, nil
	}
	return f.ListPackagesFn(ctx, s, opt)
}

// GetPackage records the call and runs GetPackageFn when set.
func (f *Fake) GetPackage(ctx context.Context, id string) (model.PackageDetails, error) {
	f.record("GetPackage")
	if f.GetPackageFn == nil {
		return model.PackageDetails{}, nil
	}
	return f.GetPackageFn(ctx, id)
}

// DownloadPackageFile records the call and runs DownloadPackageFileFn when set.
func (f *Fake) DownloadPackageFile(ctx context.Context, p model.Package, fl model.PackageFile, limit int64) (gitlab.ArtifactStream, error) {
	f.record("DownloadPackageFile")
	if f.DownloadPackageFileFn == nil {
		return gitlab.ArtifactStream{}, nil
	}
	return f.DownloadPackageFileFn(ctx, p, fl, limit)
}

// ListImageRepositories records the call and runs ListImageRepositoriesFn when set.
func (f *Fake) ListImageRepositories(ctx context.Context, s model.Scope, name, after string) (model.Page[model.ImageRepository], error) {
	f.record("ListImageRepositories")
	if f.ListImageRepositoriesFn == nil {
		return model.Page[model.ImageRepository]{}, nil
	}
	return f.ListImageRepositoriesFn(ctx, s, name, after)
}

// ListImageTags records the call and runs ListImageTagsFn when set.
func (f *Fake) ListImageTags(ctx context.Context, repositoryID string, opt gitlab.ListTagsOptions) (model.Page[model.ImageTag], error) {
	f.record("ListImageTags")
	if f.ListImageTagsFn == nil {
		return model.Page[model.ImageTag]{}, nil
	}
	return f.ListImageTagsFn(ctx, repositoryID, opt)
}

// MergeRequestDetail records the call and runs MergeRequestDetailFn when set.
func (f *Fake) MergeRequestDetail(ctx context.Context, project string, iid int) (model.MergeRequestDetail, error) {
	f.record("MergeRequestDetail")
	if f.MergeRequestDetailFn == nil {
		return model.MergeRequestDetail{}, nil
	}
	return f.MergeRequestDetailFn(ctx, project, iid)
}

// MergeRequestDiffs records the call and runs MergeRequestDiffsFn when set.
func (f *Fake) MergeRequestDiffs(ctx context.Context, project string, iid int) (model.MergeRequestDiffs, error) {
	f.record("MergeRequestDiffs")
	if f.MergeRequestDiffsFn == nil {
		return model.MergeRequestDiffs{}, nil
	}
	return f.MergeRequestDiffsFn(ctx, project, iid)
}
