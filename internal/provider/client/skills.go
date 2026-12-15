// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import "context"

const skillsBasePath = "/api/v2/extendedAgent/skills"

// SkillEnvelope represents the top-level skill resource envelope on the SRE Agent data plane.
type SkillEnvelope = ExtensionEnvelope[SkillProperties]

// SkillProperties holds the configuration and optional server ownership fields of a skill.
type SkillProperties struct {
	Description     string                `json:"description"`
	Tools           []string              `json:"tools"`
	SkillContent    string                `json:"skillContent"`
	AdditionalFiles []SkillAdditionalFile `json:"additionalFiles"`
	OwnershipFields
}

// SkillAdditionalFile represents an additional UTF-8 file bundled with a skill.
type SkillAdditionalFile struct {
	FilePath string `json:"filePath"`
	Content  string `json:"content"`
}

func (c *Client) skills() extensionClient[SkillProperties] {
	return extensionClient[SkillProperties]{
		c:        c,
		basePath: skillsBasePath,
		wireType: "Skill",
		noun:     "skill",
		plural:   "skills",
		normalize: func(p SkillProperties) SkillProperties {
			if p.Tools == nil {
				p.Tools = []string{}
			}
			if p.AdditionalFiles == nil {
				p.AdditionalFiles = []SkillAdditionalFile{}
			}
			return p
		},
	}
}

// ListSkills returns all skills configured on the SRE Agent instance.
func (c *Client) ListSkills(ctx context.Context) ([]SkillEnvelope, error) {
	return c.skills().List(ctx)
}

// GetSkill fetches a single skill by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetSkill(ctx context.Context, name string) (*SkillEnvelope, error) {
	return c.skills().Get(ctx, name)
}

// CreateSkill creates a new skill after a pre-flight GET returns 404. Returns ErrAlreadyExists if found.
func (c *Client) CreateSkill(ctx context.Context, name string, props SkillProperties) (*SkillEnvelope, error) {
	return c.skills().Create(ctx, name, props)
}

// UpdateSkill replaces a skill via PUT while preserving unmodeled server properties.
func (c *Client) UpdateSkill(ctx context.Context, name string, props SkillProperties) (*SkillEnvelope, error) {
	return c.skills().Update(ctx, name, props)
}

// PutSkill creates or replaces a skill via PUT /api/v2/extendedAgent/skills/{name}.
func (c *Client) PutSkill(ctx context.Context, name string, props SkillProperties) (*SkillEnvelope, error) {
	return c.skills().Put(ctx, name, props)
}

// DeleteSkill removes a skill by name. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteSkill(ctx context.Context, name string) error {
	return c.skills().Delete(ctx, name)
}
