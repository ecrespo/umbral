package fyneapp

import (
	"fmt"
	"strings"
	"sync"
)

const (
	langEN           = "en"
	langES           = "es"
	i18nThreadsDraft = "threads.draft"
)

// LanguageOption describes a selectable desktop UI locale.
type LanguageOption struct {
	Code  string
	Label string
}

var supportedLanguages = []LanguageOption{
	{Code: langEN, Label: "English (en)"},
	{Code: langES, Label: "Español (es)"},
}

var messageCatalogs = map[string]map[string]string{
	langEN: {
		"tab.threads":                "Threads",
		"tab.approvals":              "Approvals",
		"tab.worktrees":              "Worktrees",
		"tab.files":                  "Files",
		"tab.mcp":                    "MCP",
		"tab.skills":                 "Skills",
		"tab.agents":                 "Agents",
		"tab.hooks":                  "Hooks",
		"tab.providers":              "Providers",
		"tab.usage":                  "Usage",
		"tab.traces":                 "Traces & Evals",
		"tab.blocks":                 "Blocks",
		"tab.settings":               "Settings",
		"usage.period":               "Period:",
		"usage.refresh":              "Refresh",
		"usage.by_provider":          "By Provider",
		"usage.by_model":             "By Model",
		"usage.empty":                "No usage loaded yet.",
		"settings.appearance":        "Appearance",
		"settings.theme":             "Theme Preset",
		"settings.accent":            "Custom Accent (#RRGGBB)",
		"settings.apply":             "Apply",
		"settings.reset":             "Reset",
		"settings.language":          "Language",
		"settings.saved":             "Preferences saved to config.toml.",
		"settings.history":           "Local Config History (local-only, never pushed)",
		"settings.snapshot":          "Snapshot Now",
		"settings.rollback":          "Rollback",
		"settings.history_none":      "No local config snapshots yet.",
		"settings.run_onboarding":    "Run Setup Wizard (Onboarding)",
		"settings.cat_models":        "Models & Routing (Applies live)",
		"settings.cat_agents":        "Agents & Harness (Requires restart)",
		"settings.cat_index":         "Semantic Index & Active AI (Requires restart)",
		"settings.cat_security":      "Security, Storage & Advanced",
		"settings.save_section":      "Save Changes",
		"settings.reload_all":        "Reload From Daemon",
		"settings.warn_remote_embed": "⚠ Sending chunks to remote embedding providers exits this machine (Art. 4).",
		"settings.warn_security_opt": "⚠ Enabling pane_history or allow_env widens local exposure (Art. 4/5).",
		"onb.title":                  "Welcome to Umbral — Setup Wizard",
		"onb.skip":                   "Skip",
		"onb.back":                   "Back",
		"onb.next":                   "Next",
		"onb.finish":                 "Save & Start",
		"onb.test_conn":              "Test Connection",
		"sidebar.hide_tooltip":       "Hide workspace sidebar (Ctrl+B)",
		"sidebar.show_tooltip":       "Show workspace sidebar (Ctrl+B)",
		"context.add_btn":            "+ Add Context",
		"context.menu_title":         "Add Context",
		"context.files":              "Files",
		"context.folder":             "Folder (Repository)",
		"context.images":             "Images",
		"context.audio":              "Audio",
		"context.video":              "Video",
		"context.mentions":           "@ Mentions",
		"context.actions":            "/ Actions",
		"context.approve_title":      "Folder Write Permission",
		"context.approve_body":       "Allow the agent to edit files and run write commands inside this folder?\n\n%s\n\nDeclining attaches it read-only (you can toggle [RO]/[RW] on its chip at any time).",
		"context.allow_write":        "Approve Write (RW)",
		"context.keep_readonly":      "Keep Read-Only (RO)",
		"context.clear_pending":      "Clear pending",
		"about.title":                "About Umbral",
		"about.tagline":              "Local-first agentic terminal in Go",
		"about.version":              "Version",
		"about.copyright":            "Copyright",
		"about.license":              "License",
		"about.developer":            "Developer",
		"about.contact":              "Contact",
		"about.repository":           "Repository",
		"about.issues":               "Issues",
		"about.runtime":              "Runtime",
		"about.copy":                 "Copy Diagnostics",
		"about.copied":               "Diagnostics copied to clipboard.",
		"about.close":                "Close",
		"rec.start":                  recStartLabel,
		"rec.stop":                   "■ Stop REC",
		"rec.manager":                "Recordings",
		"rec.empty":                  "No recordings yet. Click ● REC to start capturing terminal & agent activity.",
		"rec.pause":                  "Pause",
		"rec.resume":                 "Resume",
		"rec.delete":                 "Delete",
		"rec.export_md":              "Export .md",
		"rec.export_cast":            "Export .cast",
		"rec.export_bundle":          "Export .tar.gz",
		"target.local":               "This Computer",
		"target.local_desc":          "Runs on this machine",
		"target.local_context":       "Attach local context on this computer:",
		"target.ssh":                 "SSH Host",
		"target.ssh_desc":            "Run terminal & agent on a remote SSH server",
		"target.add_ssh":             "+ Add SSH Host…",
		"target.title":               "Execution Target",
		"target.tofu_title":          "Verify SSH Host Key (TOFU)",
		"target.tofu_trust":          "Trust & Connect",
		"target.discovered":          "Discovered in ~/.ssh/config",
		"target.saved":               "Saved SSH Hosts",
		"term.new_tab":               "+ Tab",
		"term.rename_tab":            "Rename Tab",
		"term.rename_tab_prompt":     "Tab label",
		"term.split_h":               "Split H",
		"term.split_v":               "Split V",
		"ws.new_workspace":           "+ New Workspace",
		"ws.new_workspace_title":     "New Workspace",
		"ws.folder_path":             "Working directory",
		"ws.label":                   "Label (optional)",
		"ws.new_tab":                 "New Tab",
		"ws.rename":                  "Rename Workspace…",
		"ws.rename_title":            "Rename Workspace",
		"ws.close":                   "Close Workspace",
		"ws.close_confirm_title":     "Close Workspace?",
		"ws.close_confirm_body":      "Close workspace %s and all of its terminal tabs?",
		"ws.tabs_singular":           "1 tab",
		"ws.tabs_plural":             "%d tabs",
		i18nGroupPinned:              "Pinned",
		i18nGroupToday:               "Today",
		i18nGroupYest:                "Yesterday",
		i18nGroupPrev7:               "Previous 7 Days",
		i18nGroupPrev30:              "Previous 30 Days",
		i18nGroupOlder:               "Older",
		"threads.pin":                "Pin to top",
		"threads.unpin":              "Unpin",
		"threads.rename":             "Rename",
		"threads.rename_title":       "Rename Thread",
		"threads.delete":             "Delete",
		"threads.delete_title":       "Delete Thread?",
		"threads.delete_body":        "Permanently delete thread %s and its messages? This cannot be undone.",
		"threads.filter_workspace":   "All Workspace",
		"threads.filter_tab":         "Current Tab",
		"threads.filter_pane":        "Focused Terminal",
		"threads.link_terminal":      "+ Link Terminal",
		"threads.agent_terminal":     "Agent Terminal",
		"threads.take_over":          "Take Over",
		"threads.hand_back":          "Hand Back",
		i18nThreadsDraft:             "Draft",
	},
	langES: {
		"tab.threads":                "Hilos",
		"tab.approvals":              "Aprobaciones",
		"tab.worktrees":              "Worktrees",
		"tab.files":                  "Archivos",
		"tab.mcp":                    "MCP",
		"tab.skills":                 "Habilidades",
		"tab.agents":                 "Agentes",
		"tab.hooks":                  "Hooks",
		"tab.providers":              "Proveedores",
		"tab.usage":                  "Uso",
		"tab.traces":                 "Trazas y Evals",
		"tab.blocks":                 "Bloques",
		"tab.settings":               "Ajustes",
		"usage.period":               "Período:",
		"usage.refresh":              "Actualizar",
		"usage.by_provider":          "Por Proveedor",
		"usage.by_model":             "Por Modelo",
		"usage.empty":                "Sin uso cargado aún.",
		"settings.appearance":        "Apariencia",
		"settings.theme":             "Tema",
		"settings.accent":            "Color de Acento (#RRGGBB)",
		"settings.apply":             "Aplicar",
		"settings.reset":             "Restablecer",
		"settings.language":          "Idioma",
		"settings.saved":             "Preferencias guardadas en config.toml.",
		"settings.history":           "Historial Local de Configuración (solo local, nunca se publica)",
		"settings.snapshot":          "Crear Snapshot",
		"settings.rollback":          "Revertir",
		"settings.history_none":      "Sin snapshots locales aún.",
		"settings.run_onboarding":    "Ejecutar Asistente de Inicio (Onboarding)",
		"settings.cat_models":        "Modelos y Enrutamiento (Aplica en vivo)",
		"settings.cat_agents":        "Agentes y Harness (Requiere reinicio)",
		"settings.cat_index":         "Índice Semántico y Active AI (Requiere reinicio)",
		"settings.cat_security":      "Seguridad, Almacenamiento y Avanzado",
		"settings.save_section":      "Guardar Cambios",
		"settings.reload_all":        "Recargar desde Daemon",
		"settings.warn_remote_embed": "⚠ Enviar fragmentos a embeddings remotos saca código de esta máquina (Art. 4).",
		"settings.warn_security_opt": "⚠ Activar pane_history o allow_env amplía la exposición local (Art. 4/5).",
		"onb.title":                  "Bienvenido a Umbral — Asistente de Configuración",
		"onb.skip":                   "Omitir",
		"onb.back":                   "Atrás",
		"onb.next":                   "Siguiente",
		"onb.finish":                 "Guardar y Comenzar",
		"onb.test_conn":              "Probar Conexión",
		"sidebar.hide_tooltip":       "Ocultar barra lateral (Ctrl+B)",
		"sidebar.show_tooltip":       "Mostrar barra lateral (Ctrl+B)",
		"context.add_btn":            "+ Agregar Contexto",
		"context.menu_title":         "Agregar Contexto",
		"context.files":              "Archivos",
		"context.folder":             "Carpeta (Repositorio)",
		"context.images":             "Imágenes",
		"context.audio":              "Audio",
		"context.video":              "Vídeo",
		"context.mentions":           "@ Menciones",
		"context.actions":            "/ Acciones",
		"context.approve_title":      "Permiso de Escritura en Carpeta",
		"context.approve_body":       "¿Permitir al agente editar archivos y ejecutar tareas de escritura dentro de esta carpeta?\n\n%s\n\nSi rechazas, se adjunta como solo lectura (puedes cambiar [RO]/[RW] en su etiqueta cuando quieras).",
		"context.allow_write":        "Aprobar Escritura (RW)",
		"context.keep_readonly":      "Mantener Solo Lectura (RO)",
		"context.clear_pending":      "Limpiar adjuntos",
		"about.title":                "Acerca de Umbral",
		"about.tagline":              "Terminal agéntica local-first en Go",
		"about.version":              "Versión",
		"about.copyright":            "Copyright",
		"about.license":              "Licencia",
		"about.developer":            "Desarrollador",
		"about.contact":              "Contacto",
		"about.repository":           "Repositorio",
		"about.issues":               "Incidencias",
		"about.runtime":              "Entorno",
		"about.copy":                 "Copiar diagnóstico",
		"about.copied":               "Diagnóstico copiado al portapapeles.",
		"about.close":                "Cerrar",
		"rec.start":                  recStartLabel,
		"rec.stop":                   "■ Detener REC",
		"rec.manager":                "Grabaciones",
		"rec.empty":                  "Sin grabaciones aún. Haz clic en ● REC para grabar terminal y agente.",
		"rec.pause":                  "Pausar",
		"rec.resume":                 "Reanudar",
		"rec.delete":                 "Borrar",
		"rec.export_md":              "Exportar .md",
		"rec.export_cast":            "Exportar .cast",
		"rec.export_bundle":          "Exportar .tar.gz",
		"target.local":               "Esta computadora",
		"target.local_desc":          "Se ejecuta en este equipo",
		"target.local_context":       "Adjuntar contexto local en este equipo:",
		"target.ssh":                 "Host SSH",
		"target.ssh_desc":            "Ejecuta terminal y agente en un servidor SSH remoto",
		"target.add_ssh":             "+ Agregar Host SSH…",
		"target.title":               "Destino de ejecución",
		"target.tofu_title":          "Verificar llave de host SSH (TOFU)",
		"target.tofu_trust":          "Confiar y conectar",
		"target.discovered":          "Descubiertos en ~/.ssh/config",
		"target.saved":               "Hosts SSH guardados",
		"term.new_tab":               "+ Pestaña",
		"term.rename_tab":            "Renombrar pestaña",
		"term.rename_tab_prompt":     "Nombre de pestaña",
		"term.split_h":               "Dividir H",
		"term.split_v":               "Dividir V",
		"ws.new_workspace":           "+ Nuevo Workspace",
		"ws.new_workspace_title":     "Nuevo Workspace",
		"ws.folder_path":             "Carpeta de trabajo",
		"ws.label":                   "Etiqueta (opcional)",
		"ws.new_tab":                 "Nueva pestaña",
		"ws.rename":                  "Renombrar workspace…",
		"ws.rename_title":            "Renombrar Workspace",
		"ws.close":                   "Cerrar workspace",
		"ws.close_confirm_title":     "¿Cerrar Workspace?",
		"ws.close_confirm_body":      "¿Cerrar el workspace %s y todas sus pestañas de terminal?",
		"ws.tabs_singular":           "1 pestaña",
		"ws.tabs_plural":             "%d pestañas",
		i18nGroupPinned:              "Fijados",
		i18nGroupToday:               "Hoy",
		i18nGroupYest:                "Ayer",
		i18nGroupPrev7:               "Últimos 7 días",
		i18nGroupPrev30:              "Últimos 30 días",
		i18nGroupOlder:               "Anteriores",
		"threads.pin":                "Fijar arriba",
		"threads.unpin":              "Desfijar",
		"threads.rename":             "Renombrar",
		"threads.rename_title":       "Renombrar Hilo",
		"threads.delete":             "Borrar",
		"threads.delete_title":       "¿Borrar Hilo?",
		"threads.delete_body":        "¿Borrar permanentemente el hilo %s y sus mensajes? Esta acción no se puede deshacer.",
		"threads.filter_workspace":   "Todo el Workspace",
		"threads.filter_tab":         "Pestaña actual",
		"threads.filter_pane":        "Terminal enfocada",
		"threads.link_terminal":      "+ Vincular terminal",
		"threads.agent_terminal":     "Terminal del Agente",
		"threads.take_over":          "Tomar control",
		"threads.hand_back":          "Devolver al agente",
		i18nThreadsDraft:             "Borrador",
	},
}

// SupportedLanguages returns the available UI language options in display order.
func SupportedLanguages() []LanguageOption {
	out := make([]LanguageOption, len(supportedLanguages))
	copy(out, supportedLanguages)
	return out
}

// Translator resolves localized UI strings from embedded language catalogs with English fallback
// (REQ-DSK-007).
type Translator struct {
	mu   sync.RWMutex
	lang string
}

// NewTranslator creates a Translator initialized to lang (defaulting to "en" if empty or unknown).
func NewTranslator(lang string) *Translator {
	code := strings.ToLower(strings.TrimSpace(lang))
	if _, ok := messageCatalogs[code]; !ok {
		code = langEN
	}
	return &Translator{lang: code}
}

// Language returns the active ISO 639-1 language code ("en" or "es").
func (tr *Translator) Language() string {
	tr.mu.RLock()
	defer tr.mu.RUnlock()
	return tr.lang
}

// SetLanguage switches the active UI language.
func (tr *Translator) SetLanguage(lang string) error {
	code := strings.ToLower(strings.TrimSpace(lang))
	if _, ok := messageCatalogs[code]; !ok {
		return fmt.Errorf("unsupported language %q", lang)
	}
	tr.mu.Lock()
	tr.lang = code
	tr.mu.Unlock()
	return nil
}

// T returns the localized string for key, falling back to English and finally to key itself.
func (tr *Translator) T(key string) string {
	tr.mu.RLock()
	code := tr.lang
	tr.mu.RUnlock()
	if cat, ok := messageCatalogs[code]; ok {
		if v, found := cat[key]; found {
			return v
		}
	}
	if v, found := messageCatalogs[langEN][key]; found {
		return v
	}
	return key
}

func languageLabelForCode(code string) string {
	for _, opt := range supportedLanguages {
		if opt.Code == code {
			return opt.Label
		}
	}
	return supportedLanguages[0].Label
}

func languageCodeForLabel(label string) string {
	for _, opt := range supportedLanguages {
		if opt.Label == label || opt.Code == strings.ToLower(strings.TrimSpace(label)) {
			return opt.Code
		}
	}
	return ""
}
