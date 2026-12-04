// The workspaces whose two panels keep their own hidden state and size (P93). The core mirrors this list
// (internal/core/settings_layout.go LayoutPanelWorkspaces).
export const PANEL_WORKSPACES = ["ai", "code", "test", "docs", "git"] as const;
export type PanelWs = (typeof PANEL_WORKSPACES)[number];
