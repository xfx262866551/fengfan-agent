package handler

import (
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// CloudConnectorHandler exposes REST endpoints for enterprise cloud knowledge connectors
// (`feishu_docs`, `dingtalk_docs`, `wecom_drive`, `confluence`) and per-document ACL rules (Task 218 / A124).
type CloudConnectorHandler struct {
	svc *service.CloudConnectorService
}

func NewCloudConnectorHandler(svc *service.CloudConnectorService) *CloudConnectorHandler {
	return &CloudConnectorHandler{svc: svc}
}

func connectorCallerScope(c *gin.Context) (uint64, string, bool) {
	ctx := c.Request.Context()
	caller := types.CallerFromContext(ctx)
	tenantID := caller.TenantID
	if tenantID == 0 {
		tenantID, _ = types.TenantIDFromContext(ctx)
	}
	userID := caller.UserID
	if userID == "" {
		if uid, ok := types.UserIDFromContext(ctx); ok {
			userID = uid
		} else if u, ok := ctx.Value(types.UserContextKey).(*types.User); ok && u != nil {
			userID = u.ID
		}
	}
	if tenantID == 0 || userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "error": "missing authenticated workspace context"})
		return 0, "", false
	}
	return tenantID, userID, true
}

func (h *CloudConnectorHandler) ListConnectors(c *gin.Context) {
	tenantID, _, ok := connectorCallerScope(c)
	if !ok {
		return
	}
	rows, err := h.svc.ListConnectors(c.Request.Context(), tenantID, c.Query("knowledge_base_id"))
	if errors.Is(err, service.ErrCloudConnectorForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}

func (h *CloudConnectorHandler) CreateConnector(c *gin.Context) {
	tenantID, userID, ok := connectorCallerScope(c)
	if !ok {
		return
	}
	var in service.CreateCloudConnectorInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	created, err := h.svc.CreateConnector(c.Request.Context(), tenantID, userID, in)
	if errors.Is(err, service.ErrCloudConnectorForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrInvalidCloudProvider) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": created})
}

func (h *CloudConnectorHandler) UpdateConnector(c *gin.Context) {
	tenantID, userID, ok := connectorCallerScope(c)
	if !ok {
		return
	}
	var in service.UpdateCloudConnectorInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	updated, err := h.svc.UpdateConnector(c.Request.Context(), tenantID, userID, c.Param("id"), in)
	if errors.Is(err, repository.ErrCloudConnectorNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrCloudConnectorForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": updated})
}

func (h *CloudConnectorHandler) DeleteConnector(c *gin.Context) {
	tenantID, userID, ok := connectorCallerScope(c)
	if !ok {
		return
	}
	err := h.svc.DeleteConnector(c.Request.Context(), tenantID, userID, c.Param("id"))
	if errors.Is(err, repository.ErrCloudConnectorNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrCloudConnectorForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func (h *CloudConnectorHandler) SyncConnector(c *gin.Context) {
	tenantID, userID, ok := connectorCallerScope(c)
	if !ok {
		return
	}
	res, err := h.svc.SyncConnector(c.Request.Context(), tenantID, userID, c.Param("id"), nil)
	if errors.Is(err, repository.ErrCloudConnectorNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrCloudConnectorForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func (h *CloudConnectorHandler) ListDocumentACLRules(c *gin.Context) {
	tenantID, _, ok := connectorCallerScope(c)
	if !ok {
		return
	}
	rules, err := h.svc.ListDocumentACLRules(c.Request.Context(), tenantID, c.Param("id"))
	if errors.Is(err, service.ErrCloudConnectorForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rules})
}

func (h *CloudConnectorHandler) GetDocumentACL(c *gin.Context) {
	tenantID, _, ok := connectorCallerScope(c)
	if !ok {
		return
	}
	rule, err := h.svc.GetDocumentACL(c.Request.Context(), tenantID, c.Param("id"), c.Param("doc_id"))
	if errors.Is(err, service.ErrCloudConnectorForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rule})
}

func (h *CloudConnectorHandler) UpsertDocumentACL(c *gin.Context) {
	tenantID, userID, ok := connectorCallerScope(c)
	if !ok {
		return
	}
	var rule types.KBDocumentACLRule
	if err := c.ShouldBindJSON(&rule); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	rule.KnowledgeBaseID = c.Param("id")
	rule.KnowledgeID = c.Param("doc_id")
	saved, err := h.svc.UpsertDocumentACL(c.Request.Context(), tenantID, userID, &rule)
	if errors.Is(err, service.ErrCloudConnectorForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": saved})
}
