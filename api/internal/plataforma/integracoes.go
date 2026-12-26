package plataforma

import (
	"context"
	"sort"
	"strconv"
	"time"

	"nitrous/api/internal/platform/texto"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---------- Integrações por empresa (CD-13) ----------
// Só tipo, estado e datas. Nunca token, segredo, URL do webhook nem texto de erro.

type IntegracaoEmpresa struct {
	EmpresaID    uuid.UUID  `json:"empresa_id"`
	Empresa      string     `json:"empresa"`
	Tipo         string     `json:"tipo" enum:"canal,banco,webhook,pagamento"`
	Nome         string     `json:"nome" doc:"Canal de venda, código do banco, «mercadopago» ou o rótulo fixo do webhook"`
	Estado       string     `json:"estado" enum:"conectada,falhando,reconectar,desligado,pausado,desativada"`
	Situacao     string     `json:"situacao" enum:"ok,atencao,critico"`
	Aviso        string     `json:"aviso,omitempty"`
	ExpiraEm     *time.Time `json:"expira_em,omitempty" doc:"Vencimento do token (canal) ou do certificado (banco)"`
	DiasExpirar  *int       `json:"dias_para_expirar,omitempty"`
	UltimaSyncEm *time.Time `json:"ultima_sync_em,omitempty"`
	Falhas       int        `json:"falhas"`
}

type IntegracoesPlataforma struct {
	Total            int                 `json:"total"`
	Conectadas       int                 `json:"conectadas"`
	ComProblema      int                 `json:"com_problema"`
	TokensVencendo   int                 `json:"tokens_vencendo" doc:"Token ou certificado vencendo em até 15 dias"`
	WebhooksFalhando int                 `json:"webhooks_falhando"`
	Itens            []IntegracaoEmpresa `json:"itens" doc:"Os problemas primeiro; no máximo 300"`
	Alertas          []Alerta            `json:"alertas"`
	Nota             string              `json:"nota"`
}

const diasTokenVencendo = 15

// alertaIntegracoes avisa as integrações que pedem atenção.
func alertaIntegracoes(n int) Alerta {
	return Alerta{Nivel: "atencao", Area: "empresas", Titulo: texto.Plural(n, "integração", "integrações") + " com problema", Chave: strconv.Itoa(n) + " integração(ões) com problema", Detalhe: "Integração parada é pedido perdido para a empresa: avise quem administra."}
}

func (s *Service) Integracoes(ctx context.Context) (IntegracoesPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IntegracoesPlataforma{}, err
	}
	out := IntegracoesPlataforma{Itens: []IntegracaoEmpresa{}, Alertas: []Alerta{},
		Nota: "Canais de venda, bancos por API, webhooks de saída e Mercado Pago (só estado, vencimento e contagem de falhas)."}
	var itens []IntegracaoEmpresa
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		info, err := s.infoEmpresas(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT empresa_id, tipo, nome, estado, expira_em, ultima_sync_em, falhas FROM app_console_integracoes()`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x IntegracaoEmpresa
			if err := rows.Scan(&x.EmpresaID, &x.Tipo, &x.Nome, &x.Estado, &x.ExpiraEm, &x.UltimaSyncEm, &x.Falhas); err != nil {
				return err
			}
			e, ok := info[x.EmpresaID]
			if !ok || e.Situacao == "cancelada" {
				continue
			}
			x.Empresa = e.Nome
			itens = append(itens, x)
		}
		return rows.Err()
	})
	if err != nil {
		return out, err
	}
	agora := s.Now()
	for i := range itens {
		x := &itens[i]
		x.Situacao = "ok"
		if x.ExpiraEm != nil {
			dias := int(x.ExpiraEm.Sub(agora).Hours() / 24)
			if x.ExpiraEm.Before(agora) {
				dias = -1
			}
			x.DiasExpirar = &dias
		}
		switch {
		case x.Estado == "falhando" || x.Estado == "reconectar" || x.Estado == "desligado":
			x.Situacao = "critico"
			x.Aviso = map[string]string{"falhando": "Falhando agora", "reconectar": "Precisa ser reconectada", "desligado": "Desligado pelo sistema depois de muitas falhas"}[x.Estado]
			if x.Tipo == "webhook" {
				out.WebhooksFalhando++
			}
		case x.Estado == "pausado" || x.Estado == "desativada":
			x.Situacao = "ok"
			x.Aviso = "Pausada pela empresa"
		}
		if x.DiasExpirar != nil && *x.DiasExpirar <= diasTokenVencendo && x.Estado != "desativada" {
			out.TokensVencendo++
			if x.Situacao == "ok" {
				x.Situacao = "atencao"
			}
			if *x.DiasExpirar < 0 {
				x.Situacao = "critico"
				x.Aviso = "Vencido"
			} else if x.Aviso == "" {
				x.Aviso = "Vence em " + texto.Plural(*x.DiasExpirar, "dia", "dias")
			}
		}
		out.Total++
		if x.Estado == "conectada" && x.Situacao == "ok" {
			out.Conectadas++
		}
		if x.Situacao != "ok" {
			out.ComProblema++
		}
	}
	peso := map[string]int{"critico": 0, "atencao": 1, "ok": 2}
	sort.SliceStable(itens, func(i, j int) bool {
		if peso[itens[i].Situacao] != peso[itens[j].Situacao] {
			return peso[itens[i].Situacao] < peso[itens[j].Situacao]
		}
		return itens[i].Empresa < itens[j].Empresa
	})
	if len(itens) > 300 {
		itens = itens[:300]
	}
	out.Itens = append(out.Itens, itens...)
	if out.ComProblema > 0 {
		out.Alertas = append(out.Alertas, alertaIntegracoes(out.ComProblema))
	}
	s.auditarLeitura(ctx, d, "integracoes")
	return out, nil
}
