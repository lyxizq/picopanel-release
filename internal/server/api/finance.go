package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"lz-monitor/internal/server/store"
)

// FinanceHandler 资产管理（2026-12-01 定存收窄版）：定期存款 CRUD + 结清 +
// 统计。管理员专属模块（不进 familyRoutes，受限用户 deny-by-default 403）。
type FinanceHandler struct {
	st *store.Store
}

// NewFinanceHandler 创建 handler。
func NewFinanceHandler(st *store.Store) *FinanceHandler { return &FinanceHandler{st: st} }

// Deposits 定存清单（在存在前）+ 统计（服务端现算）。
func (h *FinanceHandler) Deposits(c *gin.Context) {
	list, err := h.st.ListFinanceDeposits()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询定期存款失败"})
		return
	}
	stats, err := h.st.FinanceDepositStats()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "统计失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": list, "stats": stats})
}

type financeDepositReq struct {
	Name       string  `json:"name" binding:"required"`
	Depositor  string  `json:"depositor"`
	// online 线上 / paper 纸质（空=未填）
	DepositMethod string `json:"deposit_method"`
	// 存款类型自由字符串（清单存 settings 键，POST /finance-deposit-types 追加）
	DepositType string  `json:"deposit_type"`
	Principal   float64 `json:"principal"`
	Rate       float64 `json:"rate"`
	TermMonths int     `json:"term_months"`
	StartDate  string  `json:"start_date"`
	// 留空=起始+存期自动推算
	MaturityDate string `json:"maturity_date"`
	Notes        string `json:"notes"`
}

// CreateDeposit 新建定存（利息/本息服务端现算随响应带回）。
func (h *FinanceHandler) CreateDeposit(c *gin.Context) {
	var req financeDepositReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不完整（存款名称必填）"})
		return
	}
	d := &store.FinanceDeposit{Name: req.Name, Depositor: req.Depositor, DepositMethod: req.DepositMethod,
		DepositType: req.DepositType, Principal: req.Principal, Rate: req.Rate,
		TermMonths: req.TermMonths, StartDate: req.StartDate, MaturityDate: req.MaturityDate, Notes: req.Notes}
	if err := h.st.CreateFinanceDeposit(d); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, d)
}

// UpdateDeposit 编辑定存（改到期日重置 10 日提醒标记；状态走结清）。
func (h *FinanceHandler) UpdateDeposit(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的定存 ID"})
		return
	}
	var req financeDepositReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不完整（存款名称必填）"})
		return
	}
	d := &store.FinanceDeposit{ID: id, Name: req.Name, Depositor: req.Depositor, DepositMethod: req.DepositMethod,
		DepositType: req.DepositType, Principal: req.Principal, Rate: req.Rate,
		TermMonths: req.TermMonths, StartDate: req.StartDate, MaturityDate: req.MaturityDate, Notes: req.Notes}
	if err := h.st.UpdateFinanceDeposit(d); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	out, err := h.st.GetFinanceDeposit(id)
	if err != nil {
		c.JSON(http.StatusOK, d)
		return
	}
	c.JSON(http.StatusOK, out)
}

// RemoveDeposit 删除定存（任意状态物理删除）。
func (h *FinanceHandler) RemoveDeposit(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的定存 ID"})
		return
	}
	if err := h.st.DeleteFinanceDeposit(id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 0})
}

// SettleDeposit 结清定存（置 settled 留档，提醒出窗静默）。
func (h *FinanceHandler) SettleDeposit(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的定存 ID"})
		return
	}
	if err := h.st.SettleFinanceDeposit(id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	out, err := h.st.GetFinanceDeposit(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 0})
		return
	}
	c.JSON(http.StatusOK, out)
}

// DepositTypes 存款类型清单（内置四类 + 手动追加，清单存 settings 键）。
func (h *FinanceHandler) DepositTypes(c *gin.Context) {
	types, err := h.st.FinanceDepositTypes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查询类型清单失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": types})
}

// AddDepositType 手动追加存款类型（trim 去重，返回追加后完整清单）。
func (h *FinanceHandler) AddDepositType(c *gin.Context) {
	var req struct {
		Name string `json:"name" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "参数不完整（名称必填）"})
		return
	}
	types, err := h.st.AddFinanceDepositType(req.Name)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": types})
}

// Breakdown 统计图数据（在存定存按 存款人/类型/方式 三维度本金合计，一次取齐）。
func (h *FinanceHandler) Breakdown(c *gin.Context) {
	bd, err := h.st.FinanceBreakdown()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "统计失败"})
		return
	}
	c.JSON(http.StatusOK, bd)
}
