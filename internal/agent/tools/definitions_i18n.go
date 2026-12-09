package tools

import "strings"

// toolLabelEN maps tool names to English display labels.
var toolLabelEN = map[string]string{
	ToolThinking:               "Thinking",
	ToolTodoWrite:              "Make a Plan",
	ToolAskUser:                "Ask User",
	ToolGenerateMarketingImage: "Generate Marketing Image",
	ToolSubmitDocumentWorkflow: "Submit Document Approval",
	ToolRunAgentWorkflow:       "Run Visual Workflow",
	ToolSearchConversations:    "Review Past Conversations",
	ToolSearchKnowledge:        "Search Knowledge Base",
	ToolReadDocument:           "Read Document",
	ToolListDocuments:          "Browse Documents",
	ToolQueryKnowledgeGraph:    "Query Knowledge Graph",
	ToolDatabaseQuery:          "Query Database",
	ToolWikiSearch:             "Search Wiki",
	ToolWikiReadPage:           "Read Wiki Page",
	ToolWikiFlagIssue:          "Flag Wiki Issue",
	ToolWikiWritePage:          "Create/Overwrite Wiki",
	ToolWikiReplaceText:        "Partial Replace Wiki",
	ToolWikiRenamePage:         "Rename Wiki",
	ToolWikiDeletePage:         "Delete Wiki",
	ToolWikiReadIssue:          "View Wiki Issue",
	ToolWikiUpdateIssue:        "Update Wiki Issue Status",
	ToolDataAnalysis:           "Data Analysis",
	ToolDataSchema:             "View Data Schema",
	ToolQueryExternalDB:        "Query External Data Source",
}

// toolDescEN maps tool names to English descriptions.
var toolDescEN = map[string]string{
	ToolThinking:               "Dynamic and reflective problem-solving thinking tool",
	ToolTodoWrite:              "Create a structured research plan",
	ToolAskUser:                "Pop up a card to ask the user when additional info or a choice is needed",
	ToolGenerateMarketingImage: "Generate poster/social media images; supports image-to-image; results shown in chat and pushed to canvas",
	ToolSubmitDocumentWorkflow: "Submit drafted documents to a review workflow (approval managed in document workflow page)",
	ToolRunAgentWorkflow:       "List or run published visual Agent workflows (DAG pipeline) in the workspace",
	ToolSearchConversations:    "Search the user's own conversation history",
	ToolSearchKnowledge:        "Semantic, keyword, or hybrid retrieval over knowledge base chunks",
	ToolReadDocument:           "Read document metadata and chunk content; supports paging and in-document search",
	ToolListDocuments:          "Browse documents in a knowledge base by page",
	ToolQueryKnowledgeGraph:    "Query relationships from the knowledge graph",
	ToolDatabaseQuery:          "Query information from the database",
	ToolWikiSearch:             "Search for pages in the Wiki",
	ToolWikiReadPage:           "Read the content of a specific Wiki page",
	ToolWikiFlagIssue:          "Flag factual errors or merge conflicts on a page",
	ToolWikiWritePage:          "Create a new page or fully overwrite an existing page",
	ToolWikiReplaceText:        "Replace specific text in a Wiki page",
	ToolWikiRenamePage:         "Rename a Wiki page and auto-update linked references",
	ToolWikiDeletePage:         "Delete a Wiki page and auto-clean dead links",
	ToolWikiReadIssue:          "View details of a specific Wiki page issue",
	ToolWikiUpdateIssue:        "Update the status of a specific Wiki page issue",
	ToolDataAnalysis:           "Understand data files and perform data analysis",
	ToolDataSchema:             "Get metadata for table files",
	ToolQueryExternalDB:        "Query authorized external business databases (OA/ERP etc.) in read-only mode",
}

// isChineseLocale reports whether locale should use Chinese labels.
// Empty string is treated as Chinese for backward compatibility.
func isChineseLocale(locale string) bool {
	locale = strings.ToLower(strings.TrimSpace(locale))
	return locale == "" || strings.HasPrefix(locale, "zh")
}

// AvailableToolDefinitionsForLocale returns the same tool list as
// AvailableToolDefinitions, with Label and Description localized:
// Chinese for zh*/empty, English for everything else.
func AvailableToolDefinitionsForLocale(locale string) []AvailableTool {
	defs := AvailableToolDefinitions()
	if isChineseLocale(locale) {
		return defs
	}
	out := make([]AvailableTool, len(defs))
	copy(out, defs)
	for i := range out {
		if label, ok := toolLabelEN[out[i].Name]; ok {
			out[i].Label = label
		}
		if desc, ok := toolDescEN[out[i].Name]; ok {
			out[i].Description = desc
		}
	}
	return out
}

// BuildAgentToolCatalogForLocale is BuildAgentToolCatalog with localized
// labels and descriptions.
func BuildAgentToolCatalogForLocale(locale string) AgentToolCatalog {
	definitions := AvailableToolDefinitionsForLocale(locale)
	infos := make([]AgentToolInfo, 0, len(definitions))
	for _, definition := range definitions {
		requirement := ToolCapabilityRequirements[definition.Name]
		infos = append(infos, AgentToolInfo{
			AvailableTool: definition,
			Requirement: AgentToolRequirement{
				AnyOf: append([]KBCapability(nil), requirement.AnyOf...),
				AllOf: append([]KBCapability(nil), requirement.AllOf...),
			},
		})
	}
	return AgentToolCatalog{
		Tools:              infos,
		DefaultTools:       DefaultAllowedTools(),
		SwitchManagedTools: SwitchManagedTools(),
	}
}
