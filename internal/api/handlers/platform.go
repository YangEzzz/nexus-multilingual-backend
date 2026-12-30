package handlers

import (
	"choice-matrix-backend/internal/models"
	"choice-matrix-backend/internal/repository"
	"fmt"
	"github.com/gin-gonic/gin"
	"strconv"
)

func project(c *gin.Context) uint { v, _ := strconv.ParseUint(c.Param("id"), 10, 32); return uint(v) }

func platform(c *gin.Context) uint {
	v, err := strconv.ParseUint(c.DefaultQuery("platform_id", "0"), 10, 32)
	if err != nil {
		return ^uint(0) >> 1
	}
	return uint(v)
}

func respond(c *gin.Context, data any, err error) {
	if err != nil {
		c.JSON(200, gin.H{"code": 400, "message": err.Error()})
		return
	}
	c.JSON(200, gin.H{"code": 200, "data": data})
}

func (h *TermHandler) Platforms(c *gin.Context) {
	list, err := h.repo.Platforms(project(c))
	respond(c, list, err)
}

func (h *TermHandler) Configure(c *gin.Context) {
	var p models.ProjectPlatform
	if err := c.ShouldBindJSON(&p); err != nil {
		respond(c, nil, err)
		return
	}
	respond(c, nil, h.repo.Configure(project(c), c.MustGet("userID").(uint), p, c.Query("delete") == "true"))
}

func (h *TermHandler) Change(c *gin.Context) {
	var req repository.PlatformChange
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, nil, err)
		return
	}
	result, err := h.repo.Change(project(c), c.MustGet("userID").(uint), req)
	respond(c, result, err)
}

func (h *TermHandler) ExportPreview(c *gin.Context) {
	var req termExportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respond(c, nil, err)
		return
	}
	terms, missing, err := h.repo.TermsForScope(project(c), req.Scope)
	respond(c, gin.H{"missing": missing, "count": len(terms)}, err)
}

func (h *TermHandler) owned(c *gin.Context, ids []uint) bool {
	if h.repo.Owns(project(c), ids) {
		return true
	}
	respond(c, nil, fmt.Errorf("词条不属于当前项目"))
	return false
}
