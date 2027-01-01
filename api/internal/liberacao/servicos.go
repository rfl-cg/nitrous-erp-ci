// Package liberacao responde «esta empresa pode usar o serviço X?» (SAAS-02). Nesta fase ele só observa: conta o que SERIA bloqueado e nunca
// nega, esconde nem atrasa nada. Qualquer erro, dado ausente ou serviço desconhecido vale como liberado.
package liberacao

import "strings"

// Códigos dos serviços do catálogo (plataforma_servicos). Tudo o que não está na tabela abaixo é da base, sempre liberada.
const (
	Fiscal            = "fiscal"
	VendasOnline      = "vendas_online"
	CRMRotas          = "crm_rotas"
	Marketing         = "marketing"
	WhatsApp          = "whatsapp"
	AssistenteIA      = "assistente_ia"
	ContabilidadeSPED = "contabilidade_sped"
	AgendaEquipe      = "agenda_equipe"
)

// Todos é o serviço «*» de uma liberação: vale para qualquer um.
const Todos = "*"

// porPermissao é a única tabela de «permissão → serviço». Chave terminada em ponto é prefixo; as demais são a permissão exata.
// No fiscal só entram as ações de emitir e configurar: notas já emitidas (ver, cancelar, exportar), pacote do contador e notas de compras
// são da base, porque dados exportados e notas emitidas nunca ficam presos a um serviço.
var porPermissao = map[string]string{
	"fiscal.notas.criar":        Fiscal,
	"fiscal.notas.editar":       Fiscal,
	"fiscal.notas.excluir":      Fiscal,
	"fiscal.notas.emitir":       Fiscal,
	"fiscal.nfse.criar":         Fiscal,
	"fiscal.nfse.editar":        Fiscal,
	"fiscal.nfse.excluir":       Fiscal,
	"fiscal.nfse.emitir":        Fiscal,
	"fiscal.mdfe.emitir":        Fiscal,
	"fiscal.auxiliares.criar":   Fiscal,
	"fiscal.auxiliares.editar":  Fiscal,
	"fiscal.auxiliares.excluir": Fiscal,
	"fiscal.certificado.editar": Fiscal,
	"canais.":                   VendasOnline,
	"rotas.":                    CRMRotas,
	"prospeccao.":               CRMRotas,
	"cadastros.carteira.":       CRMRotas,
	"marketing.campanhas.":      Marketing,
	"marketing.promocoes.":      Marketing,
	"marketing.fidelidade.":     Marketing,
	"conversas.":                WhatsApp,
	"config.canais":             WhatsApp,
	"config.canais.ver":         WhatsApp,
	"ia.usar":                   AssistenteIA,
	"ia.agir":                   AssistenteIA,
	"config.contabilidade":      ContabilidadeSPED,
	"agenda.":                   AgendaEquipe,
}

// servicoDe devolve o serviço de uma permissão; vazio = base.
func servicoDe(perm string) string {
	if s, ok := porPermissao[perm]; ok {
		return s
	}
	for i := len(perm) - 1; i > 0; i-- {
		if perm[i] == '.' {
			if s, ok := porPermissao[perm[:i+1]]; ok {
				return s
			}
		}
	}
	return ""
}

// ServicoDaPermissao devolve o serviço de um pedido de permissão do perms.Require («a|b» = qualquer uma). Só há serviço quando TODAS as
// alternativas são do mesmo: havendo uma da base, ou de serviços diferentes, vale a base (na dúvida, não conta).
func ServicoDaPermissao(perm string) string {
	primeira, resto, mais := strings.Cut(perm, "|")
	s := servicoDe(primeira)
	for mais && s != "" {
		var alt string
		alt, resto, mais = strings.Cut(resto, "|")
		if servicoDe(alt) != s {
			return ""
		}
	}
	return s
}

// PermissoesDaTabela são as chaves da tabela (o teste confere que cada uma existe no catálogo de permissões).
func PermissoesDaTabela() map[string]string { return porPermissao }
