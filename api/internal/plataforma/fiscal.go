package plataforma

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---------- Fiscal da plataforma (CD-06) ----------

type NotasDia struct {
	Dia  string `json:"dia" doc:"AAAA-MM-DD"`
	NFe  int    `json:"nfe"`
	NFCe int    `json:"nfce"`
	NFSe int    `json:"nfse"`
}

type Rejeicao struct {
	Codigo   int    `json:"codigo"`
	Motivo   string `json:"motivo"`
	Notas    int    `json:"notas"`
	Empresas int    `json:"empresas"`
}

type CertificadoVencendo struct {
	EmpresaID uuid.UUID `json:"empresa_id"`
	Empresa   string    `json:"empresa"`
	Tipo      string    `json:"tipo"`
	ValidoAte time.Time `json:"valido_ate"`
	Dias      int       `json:"dias" doc:"Negativo: já venceu"`
	Faixa     string    `json:"faixa" enum:"vencido,7,15,30"`
}

type EmpresaSemCSC struct {
	EmpresaID uuid.UUID `json:"empresa_id"`
	Empresa   string    `json:"empresa"`
}

type UFSituacao struct {
	UF           string `json:"uf"`
	Notas24h     int    `json:"notas_24h"`
	Rejeitadas   int    `json:"rejeitadas_24h"`
	Contingencia int    `json:"contingencia"`
	Estado       string `json:"estado" enum:"ok,atencao,critico"`
}

type Fiscal struct {
	NotasHoje            int                   `json:"notas_hoje"`
	NFeHoje              int                   `json:"nfe_hoje"`
	NFCeHoje             int                   `json:"nfce_hoje"`
	NFSeHoje             int                   `json:"nfse_hoje"`
	RejeitadasHoje       int                   `json:"rejeitadas_hoje"`
	Contingencia         int                   `json:"em_contingencia"`
	EmpresasContingencia int                   `json:"empresas_em_contingencia"`
	SemCSC               []EmpresaSemCSC       `json:"sem_csc"`
	PorDia               []NotasDia            `json:"por_dia" doc:"14 dias"`
	Rejeicoes            []Rejeicao            `json:"rejeicoes_7_dias"`
	Certificados         []CertificadoVencendo `json:"certificados_vencendo"`
	CertificadosTotal    int                   `json:"certificados_total"`
	PorUF                []UFSituacao          `json:"por_uf" doc:"Derivado das nossas emissões das últimas 24 h; não consulta a SEFAZ"`
	Alertas              []Alerta              `json:"alertas"`
}

func faixaCert(dias int) string {
	switch {
	case dias < 0:
		return "vencido"
	case dias <= 7:
		return "7"
	case dias <= 15:
		return "15"
	}
	return "30"
}

func (s *Service) Fiscal(ctx context.Context) (Fiscal, error) {
	if _, err := s.Dono(ctx); err != nil {
		return Fiscal{}, err
	}
	return s.fiscal(ctx)
}

const hojeSP = `(date_trunc('day', now() AT TIME ZONE 'America/Sao_Paulo') AT TIME ZONE 'America/Sao_Paulo')`

func (s *Service) fiscal(ctx context.Context) (Fiscal, error) {
	out := Fiscal{SemCSC: []EmpresaSemCSC{}, PorDia: []NotasDia{}, Rejeicoes: []Rejeicao{}, Certificados: []CertificadoVencendo{}, PorUF: []UFSituacao{}, Alertas: []Alerta{}}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM app_console_notas_fiscais() WHERE modelo = 55 AND status = 'autorizada' AND NOT simulado AND deleted_at IS NULL AND coalesce(autorizada_em, emissao) >= `+hojeSP+`)::int,
			(SELECT count(*) FROM app_console_notas_fiscais() WHERE modelo = 65 AND status = 'autorizada' AND NOT simulado AND deleted_at IS NULL AND coalesce(autorizada_em, emissao) >= `+hojeSP+`)::int,
			(SELECT count(*) FROM app_console_notas_servico() WHERE status = 'aprovada' AND NOT simulada AND deleted_at IS NULL AND created_at >= `+hojeSP+`)::int,
			(SELECT count(*) FROM app_console_notas_fiscais() WHERE status = 'rejeitada' AND NOT simulado AND deleted_at IS NULL AND created_at >= `+hojeSP+`)::int,
			(SELECT count(*) FROM app_console_notas_fiscais() WHERE contingencia_em IS NOT NULL AND normal_enviada_em IS NULL AND status NOT IN ('cancelada', 'rejeitada', 'inutilizada') AND NOT simulado AND deleted_at IS NULL)::int,
			(SELECT count(DISTINCT tenant_id) FROM app_console_notas_fiscais() WHERE contingencia_em IS NOT NULL AND normal_enviada_em IS NULL AND status NOT IN ('cancelada', 'rejeitada', 'inutilizada') AND NOT simulado AND deleted_at IS NULL)::int`).
			Scan(&out.NFeHoje, &out.NFCeHoje, &out.NFSeHoje, &out.RejeitadasHoje, &out.Contingencia, &out.EmpresasContingencia); err != nil {
			return err
		}
		out.NotasHoje = out.NFeHoje + out.NFCeHoje + out.NFSeHoje

		// notas por dia e modelo (14 dias), dia de São Paulo
		dias := map[string]*NotasDia{}
		rows, err := tx.Query(ctx, `SELECT to_char(d, 'YYYY-MM-DD'), modelo, n FROM (
			SELECT (coalesce(autorizada_em, emissao) AT TIME ZONE 'America/Sao_Paulo')::date AS d, modelo::int AS modelo, count(*)::int AS n
			FROM app_console_notas_fiscais() WHERE status = 'autorizada' AND NOT simulado AND deleted_at IS NULL AND coalesce(autorizada_em, emissao) >= now() - interval '15 days' GROUP BY 1, 2
			UNION ALL
			SELECT (created_at AT TIME ZONE 'America/Sao_Paulo')::date, 0, count(*)::int
			FROM app_console_notas_servico() WHERE status = 'aprovada' AND NOT simulada AND deleted_at IS NULL AND created_at >= now() - interval '15 days' GROUP BY 1) x`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var dia string
			var modelo, n int
			if err := rows.Scan(&dia, &modelo, &n); err != nil {
				rows.Close()
				return err
			}
			nd := dias[dia]
			if nd == nil {
				nd = &NotasDia{Dia: dia}
				dias[dia] = nd
			}
			switch modelo {
			case 55:
				nd.NFe += n
			case 65:
				nd.NFCe += n
			default:
				nd.NFSe += n
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		hoje := s.Now().In(br.Local())
		for i := 13; i >= 0; i-- {
			k := hoje.AddDate(0, 0, -i).Format("2006-01-02")
			if nd := dias[k]; nd != nil {
				out.PorDia = append(out.PorDia, *nd)
			} else {
				out.PorDia = append(out.PorDia, NotasDia{Dia: k})
			}
		}

		// rejeições por código (7 dias)
		rj, err := tx.Query(ctx, `SELECT coalesce(cstat, 0), coalesce(max(motivo), ''), count(*)::int, count(DISTINCT tenant_id)::int
			FROM app_console_notas_fiscais() WHERE status = 'rejeitada' AND NOT simulado AND deleted_at IS NULL AND created_at >= now() - interval '7 days'
			GROUP BY 1 ORDER BY 3 DESC LIMIT 10`)
		if err != nil {
			return err
		}
		for rj.Next() {
			var r Rejeicao
			if err := rj.Scan(&r.Codigo, &r.Motivo, &r.Notas, &r.Empresas); err != nil {
				rj.Close()
				return err
			}
			r.Motivo = texto.Reticencias(r.Motivo, 141) // até 140 runas e o «…»
			out.Rejeicoes = append(out.Rejeicoes, r)
		}
		rj.Close()
		if err := rj.Err(); err != nil {
			return err
		}

		// certificados A1 vencendo em até 30 dias (ou já vencidos)
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM app_console_fiscal_certificados()`).Scan(&out.CertificadosTotal); err != nil {
			return err
		}
		ct, err := tx.Query(ctx, `SELECT c.tenant_id, t.nome, c.tipo, c.valido_ate FROM app_console_fiscal_certificados() c JOIN app_console_tenants() t ON t.id = c.tenant_id
			WHERE c.valido_ate <= now() + interval '30 days' AND t.situacao NOT IN ('cancelada') ORDER BY c.valido_ate LIMIT 100`)
		if err != nil {
			return err
		}
		agora := s.Now()
		for ct.Next() {
			var c CertificadoVencendo
			if err := ct.Scan(&c.EmpresaID, &c.Empresa, &c.Tipo, &c.ValidoAte); err != nil {
				ct.Close()
				return err
			}
			c.Dias = diasAte(c.ValidoAte, agora)
			c.Faixa = faixaCert(c.Dias)
			out.Certificados = append(out.Certificados, c)
		}
		ct.Close()
		if err := ct.Err(); err != nil {
			return err
		}

		// empresas que já enviaram o certificado A1 (vão emitir), mas ainda sem CSC da NFC-e
		cs, err := tx.Query(ctx, `SELECT DISTINCT t.id, t.nome FROM app_console_fiscal_lojas() f JOIN app_console_tenants() t ON t.id = f.tenant_id
			WHERE coalesce(f.nfce_id_token, '') = '' AND t.situacao NOT IN ('cancelada')
			  AND EXISTS (SELECT 1 FROM app_console_fiscal_certificados() c WHERE c.tenant_id = f.tenant_id) ORDER BY t.nome LIMIT 50`)
		if err != nil {
			return err
		}
		for cs.Next() {
			var e EmpresaSemCSC
			if err := cs.Scan(&e.EmpresaID, &e.Empresa); err != nil {
				cs.Close()
				return err
			}
			out.SemCSC = append(out.SemCSC, e)
		}
		cs.Close()
		if err := cs.Err(); err != nil {
			return err
		}

		// por UF (nossas emissões das últimas 24 h)
		uf, err := tx.Query(ctx, `SELECT coalesce(nullif(fl.uf, ''), '??'), count(*)::int,
			count(*) FILTER (WHERE n.status = 'rejeitada')::int,
			count(*) FILTER (WHERE n.contingencia_em IS NOT NULL AND n.normal_enviada_em IS NULL AND n.status NOT IN ('cancelada', 'rejeitada', 'inutilizada'))::int
			FROM app_console_notas_fiscais() n LEFT JOIN app_console_fiscal_lojas() fl ON fl.tenant_id = n.tenant_id AND fl.loja_id = n.loja_id
			WHERE NOT n.simulado AND n.deleted_at IS NULL AND n.created_at >= now() - interval '24 hours' GROUP BY 1 ORDER BY 1`)
		if err != nil {
			return err
		}
		defer uf.Close()
		for uf.Next() {
			var u UFSituacao
			if err := uf.Scan(&u.UF, &u.Notas24h, &u.Rejeitadas, &u.Contingencia); err != nil {
				return err
			}
			u.Estado = "ok"
			if u.Contingencia > 0 || (u.Notas24h >= 10 && float64(u.Rejeitadas)/float64(u.Notas24h) > 0.3) {
				u.Estado = "atencao"
			}
			out.PorUF = append(out.PorUF, u)
		}
		return uf.Err()
	})
	if err != nil {
		return out, err
	}
	out.Alertas = out.alertas()
	return out, nil
}

func (f Fiscal) alertas() []Alerta {
	var a []Alerta
	var v7, v15, v30 int
	for _, c := range f.Certificados {
		switch c.Faixa {
		case "vencido", "7":
			v7++
		case "15":
			v15++
		default:
			v30++
		}
	}
	if v7 > 0 {
		a = append(a, Alerta{Nivel: "critico", Area: "fiscal", Titulo: texto.Plural(v7, "certificado A1 vencido", "certificados A1 vencidos") + " ou vencendo em 7 dias", Chave: fmt.Sprintf("%d certificado(s) A1 vencido(s) ou vencendo em 7 dias", v7), Detalhe: "A empresa deixa de emitir nota no dia seguinte ao vencimento."})
	}
	if v15+v30 > 0 {
		detalhe := "Avise as empresas para renovar."
		if v15+v30 == 1 {
			detalhe = "Avise a empresa para renovar."
		}
		a = append(a, Alerta{Nivel: "atencao", Area: "fiscal", Titulo: texto.Plural(v15+v30, "certificado A1", "certificados A1") + " vencendo em até 30 dias", Chave: fmt.Sprintf("%d certificado(s) A1 vencendo em até 30 dias", v15+v30), Detalhe: detalhe})
	}
	if f.Contingencia > 0 {
		a = append(a, Alerta{Nivel: "atencao", Area: "fiscal", Titulo: texto.Plural(f.Contingencia, "nota", "notas") + " em contingência", Chave: fmt.Sprintf("%d nota(s) em contingência", f.Contingencia), Detalhe: "em " + texto.Plural(f.EmpresasContingencia, "empresa", "empresas")})
	}
	if len(f.SemCSC) > 0 {
		detalhe := "Não emitem NFC-e até o cadastro do CSC."
		if len(f.SemCSC) == 1 {
			detalhe = "Não emite NFC-e até o cadastro do CSC."
		}
		a = append(a, Alerta{Nivel: "info", Area: "fiscal", Titulo: texto.Plural(len(f.SemCSC), "empresa", "empresas") + " sem CSC da NFC-e", Chave: fmt.Sprintf("%d empresa(s) sem CSC da NFC-e", len(f.SemCSC)), Detalhe: detalhe})
	}
	return a
}
