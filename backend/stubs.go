package main

// Placeholder Fase 3-4 (diganti implementasi asli di fase berikutnya).
import (
	"net/http"
)

func notImplemented(w http.ResponseWriter, r *http.Request) {
	writeErr(w, http.StatusNotImplemented, "belum diimplementasikan")
}
func (s *server) handleListAIModels(w http.ResponseWriter, r *http.Request)    { notImplemented(w, r) }
func (s *server) handlePurchaseAI(w http.ResponseWriter, r *http.Request)      { notImplemented(w, r) }
func (s *server) handleAIQuota(w http.ResponseWriter, r *http.Request)         { notImplemented(w, r) }
func (s *server) handleCreateAIKey(w http.ResponseWriter, r *http.Request)     { notImplemented(w, r) }
func (s *server) handleListAIKeys(w http.ResponseWriter, r *http.Request)      { notImplemented(w, r) }
func (s *server) handleDeleteAIKey(w http.ResponseWriter, r *http.Request)     { notImplemented(w, r) }
func (s *server) handleAIUsage(w http.ResponseWriter, r *http.Request)         { notImplemented(w, r) }
func (s *server) handleChatCompletions(w http.ResponseWriter, r *http.Request) { notImplemented(w, r) }
