package repository

import (
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func knowledgeBaseModelUsageBindings(kb *types.KnowledgeBase, modelID string) []types.ModelUsageBinding {
	bindings := make([]types.ModelUsageBinding, 0, 8)
	if kb.EmbeddingModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingEmbeddingModel)
	}
	if kb.SummaryModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingSummaryModel)
	}
	if kb.QuestionGenerationConfig != nil && kb.QuestionGenerationConfig.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingQuestionModel)
	}
	if kb.ImageProcessingConfig.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingImageProcessingModel)
	}
	if kb.VLMConfig.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingVLMModel)
	}
	if kb.ASRConfig.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingASRModel)
	}
	if kb.WikiConfig != nil && kb.WikiConfig.SynthesisModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingWikiSynthesisModel)
	}
	if kb.AutoTagConfig != nil && kb.AutoTagConfig.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingAutoTagModel)
	}
	return bindings
}

func customAgentModelUsageBindings(agent *types.CustomAgent, modelID string) []types.ModelUsageBinding {
	bindings := make([]types.ModelUsageBinding, 0, 6)
	if agent.Config.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingChatModel)
	}
	if agent.Config.RerankModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingRerankModel)
	}
	if agent.Config.VLMModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingVLMModel)
	}
	if agent.Config.ASRModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingASRModel)
	}
	if agent.Config.QueryUnderstandModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingQueryUnderstandModel)
	}
	if agent.Config.QuestionSuggestions != nil &&
		agent.Config.QuestionSuggestions.FollowUps.ModelID == modelID {
		bindings = append(bindings, types.ModelUsageBindingFollowUpModel)
	}
	return bindings
}

// scopeKnowledgeBasesByModelID filters knowledge_bases rows that reference
// modelID in any model-binding field.
func scopeKnowledgeBasesByModelID(db *gorm.DB, modelID string) *gorm.DB {
	if db.Dialector.Name() == "postgres" {
		return db.Where(
			"embedding_model_id = ? OR summary_model_id = ? OR "+
				"image_processing_config->>'model_id' = ? OR "+
				"vlm_config->>'model_id' = ? OR "+
				"asr_config->>'model_id' = ? OR "+
				"wiki_config->>'synthesis_model_id' = ? OR "+
				"auto_tag_config->>'model_id' = ? OR "+
				"question_generation_config->>'model_id' = ?",
			modelID, modelID, modelID, modelID, modelID, modelID, modelID, modelID,
		)
	}
	return db.Where(
		"embedding_model_id = ? OR summary_model_id = ? OR "+
			"CASE WHEN json_valid(CAST(image_processing_config AS TEXT)) THEN json_extract(CAST(image_processing_config AS TEXT), '$.model_id') END = ? OR "+
			"CASE WHEN json_valid(CAST(vlm_config AS TEXT)) THEN json_extract(CAST(vlm_config AS TEXT), '$.model_id') END = ? OR "+
			"CASE WHEN json_valid(CAST(asr_config AS TEXT)) THEN json_extract(CAST(asr_config AS TEXT), '$.model_id') END = ? OR "+
			"CASE WHEN json_valid(CAST(wiki_config AS TEXT)) THEN json_extract(CAST(wiki_config AS TEXT), '$.synthesis_model_id') END = ? OR "+
			"CASE WHEN json_valid(CAST(auto_tag_config AS TEXT)) THEN json_extract(CAST(auto_tag_config AS TEXT), '$.model_id') END = ? OR "+
			"CASE WHEN json_valid(CAST(question_generation_config AS TEXT)) THEN json_extract(CAST(question_generation_config AS TEXT), '$.model_id') END = ?",
		modelID, modelID, modelID, modelID, modelID, modelID, modelID, modelID,
	)
}

// scopeCustomAgentsByModelID filters custom_agents rows whose config JSON
// references modelID in any model-binding field.
func scopeCustomAgentsByModelID(db *gorm.DB, modelID string) *gorm.DB {
	if db.Dialector.Name() == "postgres" {
		return db.Where(
			"config->>'model_id' = ? OR config->>'rerank_model_id' = ? OR "+
				"config->>'vlm_model_id' = ? OR config->>'asr_model_id' = ? OR "+
				"config->>'query_understand_model_id' = ? OR "+
				"config->'question_suggestions'->'follow_ups'->>'model_id' = ?",
			modelID, modelID, modelID, modelID, modelID, modelID,
		)
	}
	return db.Where(
		"(json_valid(CAST(config AS TEXT)) AND ("+
			"json_extract(CAST(config AS TEXT), '$.model_id') = ? OR "+
			"json_extract(CAST(config AS TEXT), '$.rerank_model_id') = ? OR "+
			"json_extract(CAST(config AS TEXT), '$.vlm_model_id') = ? OR "+
			"json_extract(CAST(config AS TEXT), '$.asr_model_id') = ? OR "+
			"json_extract(CAST(config AS TEXT), '$.query_understand_model_id') = ? OR "+
			"json_extract(CAST(config AS TEXT), '$.question_suggestions.follow_ups.model_id') = ?))",
		modelID, modelID, modelID, modelID, modelID, modelID,
	)
}

func scopeCustomAgentsBySandboxConfigID(db *gorm.DB, configID string) *gorm.DB {
	if db.Dialector.Name() == "postgres" {
		return db.Where("config->>'sandbox_config_id' = ?", configID)
	}
	return db.Where("json_valid(CAST(config AS TEXT)) AND json_extract(CAST(config AS TEXT), '$.sandbox_config_id') = ?", configID)
}
