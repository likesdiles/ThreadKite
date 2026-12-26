package codex

// Provider IDs are operator-defined and may be domains or secrets. Expose
// only recognised labels. thread/read is configuration, not packet telemetry.
func providerLabel(id string) string {
	switch id {
	case "", "openai", "custom", "ollama", "lmstudio", "azure", "amazon-bedrock", "gcp":
		return id
	default:
		return "other"
	}
}

func (d *State) source(id, status string) {
	d.Provider = providerLabel(id)
	d.ProviderLoaded = d.Provider != "" && (status == "idle" || status == "active")
}
