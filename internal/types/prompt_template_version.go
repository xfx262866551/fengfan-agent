package types

import "time"

// PromptTemplateVersionEntity is an immutable business snapshot, independent of template deletion.
type PromptTemplateVersionEntity struct {
	ID                  string    `gorm:"primaryKey;column:id" json:"id"`
	TemplateID          string    `gorm:"column:template_id;uniqueIndex:uq_prompt_template_version" json:"template_id"`
	Version             int       `gorm:"column:version;uniqueIndex:uq_prompt_template_version" json:"version"`
	Title               string    `gorm:"column:title" json:"title"`
	GroupName           string    `gorm:"column:group_name" json:"group_name"`
	Body                string    `gorm:"column:body" json:"body"`
	Variables           string    `gorm:"column:variables" json:"-"`
	SortOrder           int       `gorm:"column:sort_order" json:"sort_order"`
	Enabled             bool      `gorm:"column:enabled" json:"enabled"`
	ActorUserID         string    `gorm:"column:actor_user_id" json:"actor_user_id"`
	ActorName           string    `gorm:"->;-:migration;column:actor_name" json:"actor_name"`
	CreatedAt           time.Time `gorm:"column:created_at" json:"created_at"`
	Operation           string    `gorm:"column:operation" json:"operation"`
	RestoredFromVersion *int      `gorm:"column:restored_from_version" json:"restored_from_version"`
}

func (PromptTemplateVersionEntity) TableName() string { return "prompt_template_versions" }
