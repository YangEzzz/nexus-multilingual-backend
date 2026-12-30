package middleware

import (
	"net/http"

	"choice-matrix-backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// AdminMiddleware protects global configuration mutations.
func AdminMiddleware(db *gorm.DB) gin.HandlerFunc {
	return configurationRole(db, false)
}

// ProjectEditorMiddleware also permits product managers to edit project settings.
func ProjectEditorMiddleware(db *gorm.DB) gin.HandlerFunc {
	return configurationRole(db, true)
}

func configurationRole(db *gorm.DB, allowProduct bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		userIDValue, exists := c.Get("userID")
		userID, ok := userIDValue.(uint)
		if !exists || !ok {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "无权修改此配置"})
			c.Abort()
			return
		}

		var user models.User
		if err := db.First(&user, userID).Error; err != nil {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "无权修改此配置"})
			c.Abort()
			return
		}
		if user.Role != "admin" && user.Role != "owner" && !(allowProduct && user.Role == "productor") {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "当前角色无权修改此配置"})
			c.Abort()
			return
		}
		c.Next()
	}
}

func TermRole(db *gorm.DB, roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var user models.User
		if db.First(&user, c.MustGet("userID").(uint)).Error == nil {
			if user.Role == "owner" || user.Role == "admin" {
				return
			}
			for _, role := range roles {
				if role == user.Role {
					return
				}
			}
		}
		c.AbortWithStatusJSON(403, gin.H{"code": 403, "message": "当前角色无权操作"})
	}
}
