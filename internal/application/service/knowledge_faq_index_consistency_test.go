package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// An append-only index exposes stale documents even when two writes share a source ID.
type faqIndexRow struct {
	ID       int64
	ChunkID  string
	SourceID string
	Content  string
}

type faqRowEngine struct {
	parentChildRetrieveEngine
	db        *gorm.DB
	deleteErr error
}

func (e *faqRowEngine) BatchIndex(_ context.Context, _ embedding.Embedder,
	infos []*types.IndexInfo, _ []types.RetrieverType,
) error {
	for _, info := range infos {
		row := faqIndexRow{ChunkID: info.ChunkID, SourceID: info.SourceID, Content: info.Content}
		if err := e.db.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func (e *faqRowEngine) DeleteByChunkIDList(_ context.Context, ids []string, _ int, _ string) error {
	if e.deleteErr != nil {
		return e.deleteErr
	}
	return e.db.Where("chunk_id IN ?", ids).Delete(&faqIndexRow{}).Error
}

func TestFAQIndexConsistency(t *testing.T) {
	for _, mode := range []types.FAQQuestionIndexMode{
		types.FAQQuestionIndexModeCombined, types.FAQQuestionIndexModeSeparate,
	} {
		t.Run(string(mode), func(t *testing.T) {
			f := newFAQWriteFixture(t)
			db, err := f.db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, db.Close()) })
			require.NoError(t, f.db.AutoMigrate(&faqIndexRow{}))
			require.NoError(t, f.db.Where("id = ?", "one").Delete(&types.Chunk{}).Error)
			f.kb.FAQConfig = &types.FAQConfig{IndexMode: types.FAQIndexModeQuestionAnswer, QuestionIndexMode: mode}
			engine := &faqRowEngine{db: f.db}
			f.svc.retrieveEngine = &fakeFanoutRegistry{
				byStore: map[string]interfaces.RetrieveEngineService{*f.kb.VectorStoreID: engine},
			}
			f.svc.modelService = parentChildModelService{embedder: parentChildEmbedder{}}
			f.svc.chunkService = &chunkService{
				chunkRepository: f.chunks, knowledgeRepo: f.svc.repo,
				kbRepository:   &imageReaderKBRepo{kb: f.kb},
				modelService:   f.svc.modelService,
				retrieveEngine: f.svc.retrieveEngine,
				ownership:      f.svc.ownership,
			}
			rows := func() []faqIndexRow {
				t.Helper()
				var result []faqIndexRow
				require.NoError(t, f.db.Order("id").Find(&result).Error)
				return result
			}
			enabled := true
			entry := types.FAQEntryPayload{
				StandardQuestion: "Travel limit", SimilarQuestions: []string{"Old limit?", "Trip budget?"},
				Answers: []string{"480 元"}, TagID: 11, IsEnabled: &enabled, IsRecommended: &enabled,
			}
			runImport := func(importMode string) *types.FAQImportProgress {
				t.Helper()
				progress := &types.FAQImportProgress{TaskID: "faq-index", KBID: f.kb.ID}
				payload := &types.FAQBatchUpsertPayload{Mode: importMode, Entries: []types.FAQEntryPayload{entry}}
				require.NoError(t, f.svc.executeFAQImport(f.ctx, progress.TaskID, f.kb.ID,
					payload, f.kb.TenantID, 0, progress))
				return progress
			}
			created, err := f.svc.CreateFAQEntry(f.ctx, f.kb.ID, &entry)
			require.NoError(t, err)
			before := rows()
			if mode == types.FAQQuestionIndexModeSeparate {
				require.Len(t, before, 3)
				var ids []string
				for _, row := range before {
					ids = append(ids, row.SourceID)
				}
				require.ElementsMatch(t, []string{created.ChunkID, created.ChunkID + "-" + hashQuestion("old limit"),
					created.ChunkID + "-" + hashQuestion("trip budget")}, ids)
			} else {
				require.Len(t, before, 1)
			}
			for _, importMode := range []string{types.FAQBatchModeAppend, types.FAQBatchModeReplace} {
				progress := runImport(importMode)
				require.Zero(t, progress.MergedCount)
				require.Empty(t, progress.SuccessEntries)
				require.Equal(t, before, rows(), "identical import must preserve index row IDs")
			}
			seedStale := func(id string) {
				t.Helper()
				for _, suffix := range []string{"-0", "-1", "-99", "-" + hashQuestion("forgotten")} {
					require.NoError(t, f.db.Create(&faqIndexRow{
						ChunkID: id, SourceID: id + suffix, Content: "Old limit? 480 元",
					}).Error)
				}
			}
			seedStale(created.ChunkID)
			entry.Answers = []string{"600 元"}
			entry.SimilarQuestions = nil
			_, err = f.svc.UpdateFAQEntry(f.ctx, f.kb.ID, created.ID, &entry)
			require.NoError(t, err)
			live := rows()
			require.Len(t, live, 1)
			require.Equal(t, created.ChunkID, live[0].SourceID)
			require.Equal(t, "Travel limit\n600 元", live[0].Content)

			entry.Answers = []string{"700 元"}
			entry.SimilarQuestions = []string{"New limit?"}
			require.EqualValues(t, 1, runImport(types.FAQBatchModeAppend).MergedCount)
			live = rows()
			if mode == types.FAQQuestionIndexModeSeparate {
				require.Len(t, live, 2)
			} else {
				require.Len(t, live, 1)
			}
			for _, row := range live {
				require.Contains(t, row.Content, "700 元")
				require.NotContains(t, row.Content, "600 元")
			}
			require.Zero(t, runImport(types.FAQBatchModeAppend).MergedCount)
			require.Equal(t, live, rows())

			seedStale(created.ChunkID)
			entry.Answers = []string{"800 元"}
			entry.SimilarQuestions = nil
			progress := runImport(types.FAQBatchModeReplace)
			require.Len(t, progress.SuccessEntries, 1)
			live = rows()
			require.Len(t, live, 1)
			require.Equal(t, "Travel limit\n800 元", live[0].Content)
			seedStale(live[0].ChunkID)
			seq := progress.SuccessEntries[0].SeqID
			engine.deleteErr = errors.New("index unavailable")
			entry.Answers = []string{"900 元"}
			_, err = f.svc.UpdateFAQEntry(f.ctx, f.kb.ID, seq, &entry)
			require.ErrorContains(t, err, "index unavailable")
			require.Len(t, rows(), 5)
			engine.deleteErr = nil
			require.NoError(t, f.svc.DeleteFAQEntries(f.ctx, f.kb.ID, []int64{seq}))
			require.Empty(t, rows())
		})
	}
}
