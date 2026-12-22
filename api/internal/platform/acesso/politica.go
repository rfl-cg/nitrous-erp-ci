package acesso

import "nitrous/api/internal/platform/authctx"

// Politica é a política crua de um principal: o que vem do banco (ou do escopo da chave) antes da compilação.
// No modo compatível ela é só a lista de concessões; as camadas novas (negações, escopos, limites, contexto) entram aqui nas tarefas seguintes.
type Politica struct {
	TenantID   string
	Tipo       string // «usuario», «chave_api», «oauth», «contador»
	Sujeito    string // usuário, chave ou conta do contador (texto, só para a chave do cache e para a explicação)
	Concessoes []string
	// Nega são as chaves exatas negadas por cima das concessões pelas camadas novas (PERM-22; vazio = nenhuma).
	Nega []string
	// Versões lidas na consulta de sessão (spec §6.5). Zero quando o principal foi montado sem passar pela sessão.
	PoliticaVersao, AcessoVersao int64
	// Modos é o modo do motor por módulo (só os que não são compat; nil quando a empresa nunca mexeu). Ver sombra.go.
	Modos map[string]Modo
}

// PoliticaDe extrai a política crua do principal.
func PoliticaDe(p authctx.Principal) Politica {
	sujeito := ""
	switch p.Tipo {
	case "chave_api":
		sujeito = p.APIKeyID.String()
	case "contador":
		sujeito = p.ContadorID.String()
	default:
		sujeito = p.UserID.String()
	}
	return Politica{TenantID: p.TenantID.String(), Tipo: p.Tipo, Sujeito: sujeito, Concessoes: p.Perms, Nega: p.PermsNega,
		PoliticaVersao: p.PoliticaVersao, AcessoVersao: p.AcessoVersao, Modos: modosDe(p.AcessoModos)}
}

// origem diz de onde vieram as concessões, para os motivos.
func (p Politica) origem() string {
	switch p.Tipo {
	case "chave_api", "oauth":
		return "escopo"
	case "contador":
		return "vinculo"
	default:
		return "grupo"
	}
}
