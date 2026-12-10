package tui

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ceffo/mrboard/internal/domain"
)

func TestAttentionKeys(t *testing.T) {
	mine := domain.MergeRequest{ProjectID: 1, IID: 1, Author: "me", Phase: domain.PhaseReadyToMerge}
	waiting := domain.MergeRequest{ProjectID: 1, IID: 2, Author: "me", Phase: domain.PhaseNeedsReview}
	others := domain.MergeRequest{ProjectID: 1, IID: 3, Author: "x", Phase: domain.PhaseReadyToMerge}

	got := attentionKeys([]domain.MergeRequest{mine, waiting, others}, "me")

	assert.Equal(t, map[domain.MRKey]bool{mine.Key(): true}, got)
}

func TestAttentionKeys_NoUserOrNothingNeeded(t *testing.T) {
	mr := domain.MergeRequest{ProjectID: 1, IID: 1, Author: "me", Phase: domain.PhaseReadyToMerge}

	assert.Nil(t, attentionKeys([]domain.MergeRequest{mr}, ""))
	assert.Nil(t, attentionKeys(nil, "me"))
}
