package main

// Placeholder Fase 3-4 (diganti implementasi asli di fase berikutnya).
import (
	"context"
	"net/http"
)

func notImplemented(w http.ResponseWriter, r *http.Request) {
	writeErr(w, http.StatusNotImplemented, "belum diimplementasikan")
}
func (s *server) handleListTemplates(w http.ResponseWriter, r *http.Request)    { notImplemented(w, r) }
func (s *server) handleCreateDeployment(w http.ResponseWriter, r *http.Request) { notImplemented(w, r) }
func (s *server) handleListDeployments(w http.ResponseWriter, r *http.Request)  { notImplemented(w, r) }
func (s *server) handleGetDeployment(w http.ResponseWriter, r *http.Request)    { notImplemented(w, r) }
func (s *server) handleStopDeployment(w http.ResponseWriter, r *http.Request)   { notImplemented(w, r) }
func (s *server) handleStartDeployment(w http.ResponseWriter, r *http.Request)  { notImplemented(w, r) }
func (s *server) handleDeleteDeployment(w http.ResponseWriter, r *http.Request) { notImplemented(w, r) }
func (s *server) handleDeploymentLogs(w http.ResponseWriter, r *http.Request)   { notImplemented(w, r) }
func (s *server) handleListAIModels(w http.ResponseWriter, r *http.Request)     { notImplemented(w, r) }
func (s *server) handlePurchaseAI(w http.ResponseWriter, r *http.Request)       { notImplemented(w, r) }
func (s *server) handleAIQuota(w http.ResponseWriter, r *http.Request)          { notImplemented(w, r) }
func (s *server) handleCreateAIKey(w http.ResponseWriter, r *http.Request)      { notImplemented(w, r) }
func (s *server) handleListAIKeys(w http.ResponseWriter, r *http.Request)       { notImplemented(w, r) }
func (s *server) handleDeleteAIKey(w http.ResponseWriter, r *http.Request)      { notImplemented(w, r) }
func (s *server) handleAIUsage(w http.ResponseWriter, r *http.Request)          { notImplemented(w, r) }
func (s *server) handleChatCompletions(w http.ResponseWriter, r *http.Request)  { notImplemented(w, r) }
func (s *server) startWorker(ctx context.Context)                               {}
