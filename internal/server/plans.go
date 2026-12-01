package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"ai-quota-monitor/internal/config"
)

type planRequest struct {
	Plan  config.PlanDefinition `json:"plan"`
	Token *string               `json:"token,omitempty"`
}

func (s *Server) handlePlans(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "POST, PUT, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !allowSettingsWrite(w, r) {
		return
	}
	var request planRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "采集源格式无效"})
		return
	}
	if r.Method != http.MethodDelete {
		request.Plan.Name = strings.TrimSpace(request.Plan.Name)
		request.Plan.URL = strings.TrimSpace(request.Plan.URL)
		request.Plan.Body = strings.TrimSpace(request.Plan.Body)
		request.Plan.AuthName = strings.TrimSpace(request.Plan.AuthName)
		for i := range request.Plan.Windows {
			window := &request.Plan.Windows[i]
			window.Label = strings.TrimSpace(window.Label)
			window.ValuePath = strings.TrimSpace(window.ValuePath)
			window.LimitPath = strings.TrimSpace(window.LimitPath)
			window.ResetPath = strings.TrimSpace(window.ResetPath)
		}
		for i := range request.Plan.Balances {
			balance := &request.Plan.Balances[i]
			balance.Label = strings.TrimSpace(balance.Label)
			balance.ValuePath = strings.TrimSpace(balance.ValuePath)
			balance.Currency = strings.TrimSpace(balance.Currency)
			balance.CurrencyPath = strings.TrimSpace(balance.CurrencyPath)
		}
		if err := request.Plan.Validate(); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	status, err := s.changePlan(r.Method, &request)
	if err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": request.Plan.ID})
}

func (s *Server) changePlan(method string, request *planRequest) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	base, _, err := config.Load(s.configPath)
	if err != nil {
		return http.StatusConflict, fmt.Errorf("无法读取采集定义: %w", err)
	}
	prefs, err := config.LoadSettings(s.configPath)
	if err != nil {
		return http.StatusConflict, err
	}
	index := -1
	for i, plan := range prefs.CustomPlans {
		if plan.ID == request.Plan.ID {
			index = i
			break
		}
	}
	if method == http.MethodPost {
		var id [12]byte
		if _, err := rand.Read(id[:]); err != nil {
			return http.StatusInternalServerError, err
		}
		request.Plan.ID = "plan-" + hex.EncodeToString(id[:])
		for _, p := range base.Providers {
			if p.ID == request.Plan.ID {
				return http.StatusConflict, fmt.Errorf("采集源标识冲突，请重试")
			}
		}
		prefs.CustomPlans = append(prefs.CustomPlans, request.Plan)
	} else if index < 0 {
		return http.StatusNotFound, fmt.Errorf("采集源不存在，请重新读取设置")
	} else if method == http.MethodDelete {
		prefs.CustomPlans = append(prefs.CustomPlans[:index], prefs.CustomPlans[index+1:]...)
		delete(prefs.Providers, request.Plan.ID)
		kept := prefs.Accounts[:0]
		for _, account := range prefs.Accounts {
			if account.BaseID == request.Plan.ID {
				delete(prefs.Providers, account.ID)
			} else {
				kept = append(kept, account)
			}
		}
		prefs.Accounts = kept
	} else {
		prefs.CustomPlans[index] = request.Plan
	}
	if method != http.MethodDelete {
		if prefs.Providers == nil {
			prefs.Providers = make(map[string]config.ProviderSettings)
		}
		options := prefs.Providers[request.Plan.ID]
		options.Name = nil
		if request.Token != nil {
			options.Token = request.Token
		}
		prefs.Providers[request.Plan.ID] = options
	}
	if err := prefs.Save(s.configPath); err != nil {
		return http.StatusInternalServerError, fmt.Errorf("无法保存采集源: %w", err)
	}
	cfg := prefs.Apply(base)
	s.cfg = cfg
	s.engine.UpdateConfig(cfg)
	return http.StatusOK, nil
}
