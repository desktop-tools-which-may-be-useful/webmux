package workspace

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func verifyWorktreeSameOnDisk(loc WorktreeLocation) error {
	rootStat, err := os.Stat(loc.Path)
	if err != nil || !rootStat.IsDir() {
		return problemf(ErrStale, "工作树目录不可访问或已被移除")
	}
	gitDir, err := worktreeGitDir(loc.Path)
	if err != nil {
		return problemf(ErrStale, "无法定位工作树 Git 目录: %v", err)
	}
	if gitStat, err := os.Stat(gitDir); err != nil || !gitStat.IsDir() {
		return problemf(ErrStale, "工作树 Git 目录不可访问")
	}
	commonStat, err := os.Stat(loc.CommonDir)
	if err != nil || !commonStat.IsDir() {
		return problemf(ErrStale, "仓库 commonDir 不可访问")
	}
	return nil
}

// Stage writes whole-file (empty HunkIDs) or selected text hunks from the worktree
// into the real Git index after verifying the captured content snapshot under the
// per-worktree write gate.
func (s *Service) Stage(ctx context.Context, req StageRequest) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	if req.Identity.Area != StageAreaUnstaged {
		return problemf(ErrInvalid, "Stage 仅接受未暂存快照身份")
	}
	cleanPath, err := validateRepoRelPath(req.Identity.Path)
	if err != nil {
		return err
	}
	loc, err := s.locateEditableWorktree(ctx, req.RepositoryID, req.WorktreeID)
	if err != nil {
		return err
	}
	if err := s.acquireWorktreeWrite(ctx, loc.Path); err != nil {
		return err
	}
	defer s.releaseWorktreeWrite(loc.Path)

	return retryStagingWrite(ctx, loc.Path, func() error {
		return s.stageSnapshot(ctx, req, loc, cleanPath)
	})
}

func (s *Service) stageSnapshot(ctx context.Context, req StageRequest, loc WorktreeLocation, cleanPath string) error {
	if err := verifyWorktreeSameOnDisk(loc); err != nil {
		return err
	}
	headOID, _ := s.resolveCommitReadOnly(ctx, loc.Path, "HEAD")
	current, err := s.inspectFileLocked(ctx, loc, headOID, StageAreaUnstaged, cleanPath, "", "")
	if err != nil {
		return err
	}
	if current.Conflicted {
		return problemf(ErrConflicted, "文件 %s 存在未解决的合并冲突，请进入冲突处理", cleanPath)
	}
	if current.Identity != req.Identity {
		return problemf(ErrStale, "文件 %s 的工作区或索引内容已变化，快照已过期，请刷新后重试", cleanPath)
	}

	if len(req.HunkIDs) > 0 && len(req.LineSelections) > 0 {
		return problemf(ErrInvalid, "不能同时指定 hunkIds 与 lineSelections")
	}
	if len(req.HunkIDs) == 0 && len(req.LineSelections) == 0 {
		return s.stageWholeFileLocked(ctx, loc.Path, cleanPath, current)
	}
	if !current.HunkStageAvailable {
		return problemf(ErrConflict, "文件 %s 不支持逐块或逐行暂存: %s", cleanPath, current.DegradeReason)
	}
	var nextBytes []byte
	if len(req.LineSelections) > 0 {
		selected, lErr := validateLineSelections(current.Hunks, req.LineSelections)
		if lErr != nil {
			return lErr
		}
		nextBytes = spliceLineSelections(current.baseBytes, current.targetBytes, selected, true)
	} else {
		keep, hErr := validateRequestedHunks(current.Hunks, req.HunkIDs)
		if hErr != nil {
			return hErr
		}
		nextBytes = spliceHunkSubset(current.baseBytes, current.targetBytes, keep)
	}
	blobOID, err := s.writeBlobWithPathFilter(ctx, loc.Path, cleanPath, nextBytes)
	if err != nil {
		return err
	}
	mode := current.Identity.TargetMode
	if !isRegularGitMode(mode) {
		mode = current.Identity.BaseMode
	}
	if !isRegularGitMode(mode) {
		mode = "100644"
	}
	_, _, err = s.gitInputOutput(ctx, loc.Path, nil, nil, "update-index", "--add", "--cacheinfo", mode+","+blobOID+","+cleanPath)
	return err
}

func (s *Service) stageWholeFileLocked(ctx context.Context, cwd, cleanPath string, current StagingFileDiff) error {
	switch current.Identity.TargetMode {
	case "":
		_, _, err := s.gitInputOutput(ctx, cwd, nil, nil, "update-index", "--force-remove", "--", cleanPath)
		return err
	case "160000":
		if current.Identity.BaseMode != "160000" {
			return problemf(ErrConflict, "路径 %s 为未跟踪嵌套 Git 仓库，请添加为子模块或移除嵌套 .git 目录", cleanPath)
		}
		if !isObjectID(current.Identity.TargetSHA256) {
			return problemf(ErrConflict, "子模块 %s 当前 HEAD 无效，无法暂存", cleanPath)
		}
		_, _, err := s.gitInputOutput(ctx, cwd, nil, nil, "update-index", "--add", "--cacheinfo", "160000,"+current.Identity.TargetSHA256+","+cleanPath)
		return err
	case "120000":
		out, _, err := s.gitInputOutput(ctx, cwd, bytes.NewReader(current.worktreeRaw), nil, "hash-object", "-w", "--no-filters", "--stdin")
		if err != nil {
			return err
		}
		blobOID := strings.TrimSpace(string(out))
		_, _, err = s.gitInputOutput(ctx, cwd, nil, nil, "update-index", "--add", "--cacheinfo", "120000,"+blobOID+","+cleanPath)
		return err
	default:
		var (
			blobOID string
			err     error
		)
		if current.worktreeRawLoaded {
			blobOID, err = s.writeBlobWithPathFilter(ctx, cwd, cleanPath, current.worktreeRaw)
		} else {
			blobOID, err = s.streamWorktreeBlobWrite(ctx, cwd, cleanPath, current.Identity.TargetSHA256, true)
		}
		if err != nil {
			return err
		}
		_, _, err = s.gitInputOutput(ctx, cwd, nil, nil, "update-index", "--add", "--cacheinfo", current.Identity.TargetMode+","+blobOID+","+cleanPath)
		return err
	}
}

// Unstage restores whole-file (empty HunkIDs) or selected text hunks in the real
// Git index back toward HEAD (or removes newly added entries when HEAD is unborn
// or lacks the file) without ever modifying working tree files on disk.
func (s *Service) Unstage(ctx context.Context, req StageRequest) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()

	if req.Identity.Area != StageAreaStaged {
		return problemf(ErrInvalid, "Unstage 仅接受已暂存快照身份")
	}
	cleanPath, err := validateRepoRelPath(req.Identity.Path)
	if err != nil {
		return err
	}
	cleanOldPath := ""
	if req.Identity.OldPath != "" {
		cleanOldPath, err = validateRepoRelPath(req.Identity.OldPath)
		if err != nil {
			return err
		}
	}

	loc, err := s.locateEditableWorktree(ctx, req.RepositoryID, req.WorktreeID)
	if err != nil {
		return err
	}
	if err := s.acquireWorktreeWrite(ctx, loc.Path); err != nil {
		return err
	}
	defer s.releaseWorktreeWrite(loc.Path)

	return retryStagingWrite(ctx, loc.Path, func() error {
		return s.unstageSnapshot(ctx, req, loc, cleanPath, cleanOldPath)
	})
}

func (s *Service) unstageSnapshot(ctx context.Context, req StageRequest, loc WorktreeLocation, cleanPath, cleanOldPath string) error {
	if err := verifyWorktreeSameOnDisk(loc); err != nil {
		return err
	}
	headOID, _ := s.resolveCommitReadOnly(ctx, loc.Path, "HEAD")
	current, err := s.inspectFileLocked(ctx, loc, headOID, StageAreaStaged, cleanPath, cleanOldPath, "")
	if err != nil {
		return err
	}
	if current.Conflicted {
		return problemf(ErrConflicted, "文件 %s 存在未解决的合并冲突，请进入冲突处理", cleanPath)
	}
	if current.Identity != req.Identity {
		return problemf(ErrStale, "文件 %s 的索引或 HEAD 已变化，快照已过期，请刷新后重试", cleanPath)
	}

	if len(req.HunkIDs) > 0 && len(req.LineSelections) > 0 {
		return problemf(ErrInvalid, "不能同时指定 hunkIds 与 lineSelections")
	}
	if len(req.HunkIDs) == 0 && len(req.LineSelections) == 0 {
		return s.unstageWholeFileLocked(ctx, loc.Path, cleanPath, cleanOldPath, current.Identity)
	}
	if !current.HunkStageAvailable {
		return problemf(ErrConflict, "文件 %s 不支持逐块或逐行取消暂存: %s", cleanPath, current.DegradeReason)
	}
	var nextBytes []byte
	allReverted := false
	if len(req.LineSelections) > 0 {
		selected, lErr := validateLineSelections(current.Hunks, req.LineSelections)
		if lErr != nil {
			return lErr
		}
		allReverted = allHunkChangesSelected(current.Hunks, selected)
		if allReverted && current.Identity.BaseOID == "" {
			_, _, err = s.gitInputOutput(ctx, loc.Path, nil, nil, "update-index", "--force-remove", "--", cleanPath)
			return err
		}
		nextBytes = spliceLineSelections(current.baseBytes, current.targetBytes, selected, false)
	} else {
		unstageSet, hErr := validateRequestedHunks(current.Hunks, req.HunkIDs)
		if hErr != nil {
			return hErr
		}
		keep := make(map[string]bool, len(current.Hunks))
		for _, h := range current.Hunks {
			if !unstageSet[h.ID] {
				keep[h.ID] = true
			}
		}
		allReverted = len(keep) == 0
		if allReverted && current.Identity.BaseOID == "" {
			_, _, err = s.gitInputOutput(ctx, loc.Path, nil, nil, "update-index", "--force-remove", "--", cleanPath)
			return err
		}
		nextBytes = spliceHunkSubset(current.baseBytes, current.targetBytes, keep)
	}
	out, _, err := s.gitInputOutput(ctx, loc.Path, bytes.NewReader(nextBytes), nil, "hash-object", "-w", "--no-filters", "--stdin")
	if err != nil {
		return err
	}
	blobOID := strings.TrimSpace(string(out))
	mode := current.Identity.TargetMode
	if allReverted && isRegularGitMode(current.Identity.BaseMode) {
		mode = current.Identity.BaseMode
	}
	if !isRegularGitMode(mode) {
		mode = "100644"
	}
	_, _, err = s.gitInputOutput(ctx, loc.Path, nil, nil, "update-index", "--add", "--cacheinfo", mode+","+blobOID+","+cleanPath)
	return err
}

func (s *Service) unstageWholeFileLocked(ctx context.Context, cwd, cleanPath, cleanOldPath string, id StageFileIdentity) error {
	if cleanOldPath != "" && id.OldBaseOID != "" && id.OldBaseMode != "" {
		if _, _, err := s.gitInputOutput(ctx, cwd, nil, nil, "update-index", "--add", "--cacheinfo", id.OldBaseMode+","+id.OldBaseOID+","+cleanOldPath); err != nil {
			return err
		}
	}
	if id.BaseOID == "" || id.BaseMode == "" {
		_, _, err := s.gitInputOutput(ctx, cwd, nil, nil, "update-index", "--force-remove", "--", cleanPath)
		return err
	}
	_, _, err := s.gitInputOutput(ctx, cwd, nil, nil, "update-index", "--add", "--cacheinfo", id.BaseMode+","+id.BaseOID+","+cleanPath)
	return err
}

func (s *Service) writeBlobWithPathFilter(ctx context.Context, cwd, cleanPath string, data []byte) (string, error) {
	out, _, err := s.gitInputOutput(ctx, cwd, bytes.NewReader(data), nil, "hash-object", "-w", "--path="+cleanPath, "--stdin")
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(string(out))
	if !isObjectID(oid) {
		return "", problemf(ErrInternal, "Git hash-object 返回了无效对象 ID")
	}
	return oid, nil
}

func validateRequestedHunks(available []StagingHunk, requested []string) (map[string]bool, error) {
	known := make(map[string]bool, len(available))
	for _, h := range available {
		known[h.ID] = true
	}
	selected := make(map[string]bool, len(requested))
	for _, id := range requested {
		if id == "" {
			return nil, problemf(ErrInvalid, "代码块标识不能为空")
		}
		if !known[id] {
			return nil, problemf(ErrStale, "代码块标识 %s 不存在于当前快照，请刷新后重试", id)
		}
		selected[id] = true
	}
	return selected, nil
}

const lockBusyRetryBudget = 2500 * time.Millisecond

// Retry from snapshot validation after the competing Git writer releases its lock.
func retryStagingWrite(ctx context.Context, cwd string, write func() error) error {
	deadline := time.Now().Add(lockBusyRetryBudget)
	err := write()
	if !errors.Is(err, ErrLocked) {
		return err
	}
	dir, dirErr := worktreeGitDir(cwd)
	if dirErr != nil {
		return err
	}
	const delay = 150 * time.Millisecond
	for errors.Is(err, ErrLocked) && time.Now().Add(delay).Before(deadline) {
		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay):
		}
		_, statErr := os.Lstat(filepath.Join(dir, "index.lock"))
		if errors.Is(statErr, os.ErrNotExist) {
			err = write()
		} else if statErr != nil {
			return err
		}
	}
	return err
}
