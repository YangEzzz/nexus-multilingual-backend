package handlers

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"strings"
)

type PromptHandler struct{ DB *gorm.DB }

func (h PromptHandler) Get(c *gin.Context) {
	db := h.DB.WithContext(c.Request.Context())
	var ready bool
	if err := db.Raw("SELECT to_regclass('nexus_translation_defaults') IS NOT NULL").Scan(&ready).Error; err != nil {
		c.JSON(200, gin.H{"code": 500, "message": "无法读取全局提示词配置"})
		return
	}
	var prompt string
	if ready {
		if err := db.Raw("SELECT prompt FROM nexus_translation_defaults WHERE id = 1").Scan(&prompt).Error; err != nil {
			c.JSON(200, gin.H{"code": 500, "message": "读取全局提示词失败"})
			return
		}
	}
	c.JSON(200, gin.H{"code": 200, "data": gin.H{"prompt": prompt, "ready": ready}})
}

func (h PromptHandler) Save(c *gin.Context) {
	var req struct {
		Prompt *string `json:"prompt"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Prompt == nil {
		c.JSON(200, gin.H{"code": 400, "message": "请提供提示词"})
		return
	}
	prompt := strings.TrimSpace(*req.Prompt)
	if err := h.DB.WithContext(c.Request.Context()).Exec("INSERT INTO nexus_translation_defaults (id,prompt) VALUES (1,?) ON CONFLICT (id) DO UPDATE SET prompt=EXCLUDED.prompt", prompt).Error; err != nil {
		c.JSON(200, gin.H{"code": 500, "message": "全局提示词保存失败，请检查数据库迁移状态"})
		return
	}
	c.JSON(200, gin.H{"code": 200, "data": gin.H{"prompt": prompt, "ready": true}})
}
