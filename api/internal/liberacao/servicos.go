// Package liberacao responde «esta empresa pode usar o serviço X?» (SAAS-02) e, com o bloqueio ativado pelo dono (SAAS-03, nasce desativado),
// diz quais permissões de criar, editar e emitir o perms.Require recusa. Ler, exportar, imprimir, excluir e cancelar nunca são bloqueados.
// Qualquer erro, dado ausente ou serviço desconhecido vale como liberado.
package liberacao

import (
	"slices"
	"strings"

	"nitrous/api/internal/platform/perms"
)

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
// Configurações dos canais de mensagem (config.canais*), contador (config.contabilidade) e carteira de clientes (cadastros.carteira.*) são da
// base. No fiscal só entram as ações de emitir e configurar: notas já emitidas (ver, cancelar, exportar), pacote do contador e notas de compras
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
	"marketing.campanhas.":      Marketing,
	"marketing.promocoes.":      Marketing,
	"marketing.fidelidade.":     Marketing,
	"conversas.":                WhatsApp,
	"ia.usar":                   AssistenteIA,
	"ia.agir":                   AssistenteIA,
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

// acoesBloqueaveis são as únicas ações que o bloqueio recusa: criar coisa nova e usar o que é pago. Ver, exportar, imprimir, excluir, cancelar
// e todas as outras nunca bloqueiam.
var acoesBloqueaveis = []string{"criar", "editar", "emitir", "agir", "usar"}

// servicoBloqueavel devolve o serviço de UMA permissão quando o bloqueio pode recusá-la; vazio = nunca bloqueia.
func servicoBloqueavel(perm string) string {
	s := servicoDe(perm)
	if s == "" || !slices.Contains(acoesBloqueaveis, perm[strings.LastIndexByte(perm, '.')+1:]) {
		return ""
	}
	return s
}

// ServicoDaPermissao devolve o serviço que um pedido do perms.Require («a|b» = qualquer uma) usa de forma bloqueável: só há serviço quando
// TODAS as alternativas são bloqueáveis e do mesmo serviço (havendo uma livre, a pessoa passa por ela). É a mesma regra da observação e do
// bloqueio, para o relatório ser igual ao que seria bloqueado.
func ServicoDaPermissao(perm string) string {
	primeira, resto, mais := strings.Cut(perm, "|")
	s := servicoBloqueavel(primeira)
	for mais && s != "" {
		var alt string
		alt, resto, mais = strings.Cut(resto, "|")
		if servicoBloqueavel(alt) != s {
			return ""
		}
	}
	return s
}

// doCatalogo são as permissões de cada serviço, tiradas do catálogo: todas (o menu marca a tela pela permissão de ver) e as que o bloqueio recusa.
var doCatalogo = func() (r struct{ todas, bloqueaveis map[string][]string }) {
	r.todas, r.bloqueaveis = map[string][]string{}, map[string][]string{}
	for _, m := range perms.Catalogo {
		for _, p := range m.Itens {
			s := servicoDe(p.Chave)
			if s == "" || slices.Contains(r.todas[s], p.Chave) {
				continue
			}
			r.todas[s] = append(r.todas[s], p.Chave)
			if servicoBloqueavel(p.Chave) != "" {
				r.bloqueaveis[s] = append(r.bloqueaveis[s], p.Chave)
			}
		}
	}
	return r
}()

// PermissoesDaTabela são as chaves da tabela (o teste confere que cada uma existe no catálogo de permissões).
func PermissoesDaTabela() map[string]string { return porPermissao }
