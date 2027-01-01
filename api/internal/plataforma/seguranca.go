package plataforma

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/texto"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---------- Segurança (CD-12) ----------
// Só números dos avisos de ataque da S-09 (que já guardam o IP mascarado), do segundo fator e das sessões. Nenhum e-mail, senha, token ou IP inteiro.

type SegDia struct {
	Dia        string `json:"dia"`
	ForcaBruta int    `json:"forca_bruta"`
	Bloqueios  int    `json:"bloqueios"`
	Varreduras int    `json:"varreduras"`
}

type SegRede struct {
	Rede     string    `json:"rede" doc:"IP já mascarado: apenas a rede"`
	Alertas  int       `json:"alertas"`
	Empresas int       `json:"empresas"`
	UltimaEm time.Time `json:"ultima_em"`
}

type SegEmpresa struct {
	EmpresaID   uuid.UUID `json:"empresa_id"`
	Empresa     string    `json:"empresa"`
	Alertas7d   int       `json:"alertas_7_dias"`
	Usuarios    int       `json:"usuarios"`
	Usuarios2FA int       `json:"usuarios_2fa"`
	Sessoes     int       `json:"sessoes_ativas"`
}

type FonteExterna struct {
	Disponivel bool   `json:"disponivel"`
	Detalhe    string `json:"detalhe"`
}

// CofreChaves é a situação da rotação da chave do cofre (SEG-16): quantos segredos cifrados (certificados, senhas, CSC, tokens) ainda
// estão em chave anterior. A chave antiga só pode sair do ambiente quando for zero. Só números: nenhuma chave nem texto aberto.
type CofreChaves struct {
	Disponivel bool           `json:"disponivel" doc:"false: o cofre não está configurado ou a contagem não pôde ser feita (veja o detalhe)"`
	Detalhe    string         `json:"detalhe"`
	ChaveAtual int            `json:"chave_atual"`
	Total      int            `json:"total"`
	EmAnterior int            `json:"em_chave_anterior"`
	PorChave   map[string]int `json:"por_chave"`
	Ausentes   []int          `json:"chaves_ausentes"`
}

type SegurancaPlataforma struct {
	ForcaBruta24h  int          `json:"forca_bruta_24h" doc:"Avisos de muitas senhas erradas"`
	Tentativas24h  int          `json:"tentativas_24h" doc:"Senhas erradas somadas nesses avisos (piso: conta apenas o excedente do limite)"`
	Bloqueios24h   int          `json:"bloqueios_24h" doc:"Acessos bloqueados pelo limite de tentativas"`
	Bloqueios7d    int          `json:"bloqueios_7_dias"`
	Varreduras24h  int          `json:"varreduras_24h" doc:"Avisos de varredura de rotas sem login"`
	Falhas2FA24h   int          `json:"falhas_2fa_24h"`
	UsuariosAtivos int          `json:"usuarios_ativos"`
	Usuarios2FA    int          `json:"usuarios_2fa"`
	Adocao2FAPct   float64      `json:"adocao_2fa_pct"`
	Sessoes        int          `json:"sessoes_ativas"`
	EmpresasSem2FA int          `json:"empresas_sem_2fa" doc:"Empresas em que ninguém usa a verificação em duas etapas"`
	PorDia         []SegDia     `json:"por_dia" doc:"14 dias"`
	Redes          []SegRede    `json:"redes_suspeitas"`
	Empresas       []SegEmpresa `json:"empresas" doc:"As 12 com mais avisos de ataque nos últimos 7 dias; sem avisos, as de menor adoção do 2º fator"`
	Varreduras     FonteExterna `json:"varreduras_ci" doc:"Trivy, Gitleaks e ZAP rodam na CI local e não deixam resultado que o console leia"`
	WAF            FonteExterna `json:"waf_cloudflare"`
	Cofre          CofreChaves  `json:"cofre" doc:"Rotação da chave do cofre: segredos ainda em chave anterior"`
	Alertas        []Alerta     `json:"alertas"`
}

// alertaBloqueios avisa as entradas bloqueadas por senha errada no último dia.
func alertaBloqueios(n int) Alerta {
	return Alerta{Nivel: "atencao", Area: "empresas", Titulo: texto.Plural(n, "entrada bloqueada", "entradas bloqueadas") + " por senhas erradas nas últimas 24 h", Chave: fmt.Sprintf("%d entrada(s) bloqueada(s) por senhas erradas nas últimas 24 h", n), Detalhe: "Confira as redes suspeitas abaixo."}
}

func (s *Service) Seguranca(ctx context.Context) (SegurancaPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return SegurancaPlataforma{}, err
	}
	out := SegurancaPlataforma{PorDia: []SegDia{}, Redes: []SegRede{}, Empresas: []SegEmpresa{}, Alertas: []Alerta{},
		Varreduras: FonteExterna{Detalhe: "Ainda sem integração: as varreduras de dependências e de segredos rodam na CI local e o resultado não chega ao console."},
		WAF:        FonteExterna{Detalhe: "Não configurado: os eventos do WAF da Cloudflare precisam do token de leitura da Cloudflare."}}
	var info map[uuid.UUID]infoEmpresa
	var todas []SegEmpresa
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if info, err = s.infoEmpresas(ctx, tx); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT forca_bruta_24h, tentativas_24h, bloqueios_24h, bloqueios_7d, varreduras_24h, falhas_2fa_24h, usuarios_ativos, usuarios_2fa, sessoes_ativas, empresas_sem_2fa
			FROM app_console_seg_resumo()`).Scan(&out.ForcaBruta24h, &out.Tentativas24h, &out.Bloqueios24h, &out.Bloqueios7d, &out.Varreduras24h, &out.Falhas2FA24h,
			&out.UsuariosAtivos, &out.Usuarios2FA, &out.Sessoes, &out.EmpresasSem2FA); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT to_char(dia, 'YYYY-MM-DD'), forca_bruta, bloqueios, varreduras FROM app_console_seg_dias(14)`)
		if err != nil {
			return err
		}
		porDia := map[string]SegDia{}
		for rows.Next() {
			var x SegDia
			if err := rows.Scan(&x.Dia, &x.ForcaBruta, &x.Bloqueios, &x.Varreduras); err != nil {
				rows.Close()
				return err
			}
			porDia[x.Dia] = x
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		ref := s.Now().In(br.Local())
		for i := 13; i >= 0; i-- {
			k := ref.AddDate(0, 0, -i).Format("2006-01-02")
			x, ok := porDia[k]
			if !ok {
				x = SegDia{Dia: k}
			}
			out.PorDia = append(out.PorDia, x)
		}
		rr, err := tx.Query(ctx, `SELECT rede, alertas, empresas, ultima_em FROM app_console_seg_redes(8)`)
		if err != nil {
			return err
		}
		for rr.Next() {
			var x SegRede
			if err := rr.Scan(&x.Rede, &x.Alertas, &x.Empresas, &x.UltimaEm); err != nil {
				rr.Close()
				return err
			}
			out.Redes = append(out.Redes, x)
		}
		rr.Close()
		if err := rr.Err(); err != nil {
			return err
		}
		er, err := tx.Query(ctx, `SELECT empresa_id, alertas_7d, usuarios, usuarios_2fa, sessoes FROM app_console_seg_empresas()`)
		if err != nil {
			return err
		}
		defer er.Close()
		for er.Next() {
			var x SegEmpresa
			if err := er.Scan(&x.EmpresaID, &x.Alertas7d, &x.Usuarios, &x.Usuarios2FA, &x.Sessoes); err != nil {
				return err
			}
			if e, ok := info[x.EmpresaID]; ok && e.viva() {
				x.Empresa = e.Nome
				todas = append(todas, x)
			}
		}
		return er.Err()
	})
	if err != nil {
		return out, err
	}
	if out.UsuariosAtivos > 0 {
		out.Adocao2FAPct = arred1(float64(out.Usuarios2FA) * 100 / float64(out.UsuariosAtivos))
	}
	pct2fa := func(x SegEmpresa) float64 {
		if x.Usuarios == 0 {
			return 1
		}
		return float64(x.Usuarios2FA) / float64(x.Usuarios)
	}
	sort.Slice(todas, func(i, j int) bool {
		if todas[i].Alertas7d != todas[j].Alertas7d {
			return todas[i].Alertas7d > todas[j].Alertas7d
		}
		if a, b := pct2fa(todas[i]), pct2fa(todas[j]); a != b {
			return a < b
		}
		return todas[i].Empresa < todas[j].Empresa
	})
	if len(todas) > 12 {
		todas = todas[:12]
	}
	out.Empresas = append(out.Empresas, todas...)
	if out.Bloqueios24h > 0 {
		out.Alertas = append(out.Alertas, alertaBloqueios(out.Bloqueios24h))
	}
	if out.ForcaBruta24h >= 10 {
		out.Alertas = append(out.Alertas, Alerta{Nivel: "critico", Area: "empresas", Titulo: "Muitos avisos de senha errada em 24 h", Detalhe: fmt.Sprintf("%d avisos de força bruta.", out.ForcaBruta24h)})
	}
	if out.Falhas2FA24h >= 20 {
		out.Alertas = append(out.Alertas, Alerta{Nivel: "atencao", Area: "empresas", Titulo: "Muitos códigos de duas etapas errados em 24 h", Detalhe: fmt.Sprintf("%d códigos errados.", out.Falhas2FA24h)})
	}
	out.Cofre = s.cofreChaves(ctx)
	switch {
	case len(out.Cofre.Ausentes) > 0:
		out.Alertas = append(out.Alertas, Alerta{Nivel: "critico", Area: "empresas", Titulo: "Há segredos cifrados com uma chave que não está no ambiente", Detalhe: "Informe a chave antiga em NITROUS_FISCAL_KEYS_ANTERIORES; sem ela esses certificados e senhas não abrem."})
	case out.Cofre.EmAnterior > 0:
		out.Alertas = append(out.Alertas, Alerta{Nivel: "info", Area: "empresas", Titulo: texto.Plural(out.Cofre.EmAnterior, "segredo", "segredos") + " ainda na chave anterior do cofre", Chave: fmt.Sprintf("%d segredo(s) ainda na chave anterior do cofre", out.Cofre.EmAnterior), Detalhe: "Rode o comando recifrar (docs/PRODUCAO.md) antes de retirar a chave antiga."})
	}
	s.auditarLeitura(ctx, d, "seguranca")
	return out, nil
}

// ComCofre liga a contagem de segredos em chave anterior (SEG-16). Sem ela, a tela diz que a contagem não está disponível.
func (s *Service) ComCofre(m *segredo.Medidor) *Service {
	s.cofreMed = m
	return s
}

func (s *Service) cofreChaves(ctx context.Context) CofreChaves {
	out := CofreChaves{PorChave: map[string]int{}, Ausentes: []int{}}
	st, err := s.cofreMed.Situacao(ctx)
	switch {
	case err == nil:
		out.Disponivel, out.ChaveAtual, out.Total, out.EmAnterior, out.PorChave, out.Ausentes = true, st.ChaveAtual, st.Total, st.EmAnterior, st.PorChave, st.Ausentes
		if out.Ausentes == nil {
			out.Ausentes = []int{}
		}
		switch {
		case len(out.Ausentes) > 0:
			out.Detalhe = "Há segredos em chave que não está no ambiente."
		case out.EmAnterior > 0:
			out.Detalhe = "Rode o comando recifrar para passar os segredos para a chave atual; só depois retire a antiga."
		default:
			out.Detalhe = "Todos os segredos estão na chave atual."
		}
	case errors.Is(err, segredo.ErrNaoConfigurado):
		out.Detalhe = "A chave do cofre (NITROUS_FISCAL_KEY) não está configurada."
	default:
		out.Detalhe = "Não foi possível contar os segredos agora."
		slog.WarnContext(ctx, "cofre: contagem de segredos por chave indisponível", "err", err)
	}
	return out
}
