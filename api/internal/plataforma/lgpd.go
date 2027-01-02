package plataforma

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/rotuloslog"
)

// ---------- LGPD e dados (CD-20) ----------
// O dono registra os pedidos de exportação e de exclusão de dados que as empresas fazem, acompanha o prazo (15 dias, como a LGPD prevê
// para a resposta completa), vê as contas canceladas que já passaram da retenção e o relatório de quem acessou o quê pelo console.
// Nada é exportado nem apagado por aqui: apagar dado é irreversível e só acontece com decisão do Rafael (AGENTS.md, regra 9).

const (
	prazoLGPD           = 15 * 24 * time.Hour
	retencaoPadrao      = 180
	retencaoMinima      = 30
	retencaoMaxima      = 1825
	maxAcessosPorPagina = 200
)

type PedidoLGPD struct {
	ID          uuid.UUID  `json:"id"`
	EmpresaID   uuid.UUID  `json:"empresa_id"`
	Empresa     string     `json:"empresa"`
	Tipo        string     `json:"tipo" enum:"exportacao,exclusao"`
	Solicitante string     `json:"solicitante"`
	Estado      string     `json:"estado" enum:"aberto,em_andamento,concluido,recusado"`
	PrazoEm     time.Time  `json:"prazo_em"`
	Vencido     bool       `json:"vencido" doc:"Passou do prazo e ainda não foi concluído nem recusado"`
	Resposta    string     `json:"resposta,omitempty"`
	CriadoPor   string     `json:"criado_por"`
	CriadoEm    time.Time  `json:"criado_em"`
	ConcluidoEm *time.Time `json:"concluido_em,omitempty"`
}

type EmpresaRetencao struct {
	EmpresaID   uuid.UUID `json:"empresa_id"`
	Empresa     string    `json:"empresa"`
	CanceladaEm time.Time `json:"cancelada_em"`
	Dias        int       `json:"dias_cancelada"`
	Pedido      bool      `json:"tem_pedido_aberto" doc:"Há pedido de exclusão ainda aberto para esta empresa"`
}

type LGPDPlataforma struct {
	Pedidos      []PedidoLGPD      `json:"pedidos"`
	Abertos      int               `json:"abertos"`
	Vencidos     int               `json:"vencidos"`
	RetencaoDias int               `json:"retencao_dias"`
	Retencao     []EmpresaRetencao `json:"retencao" doc:"Contas canceladas há mais dias que a retenção: candidatas à exclusão (nada é excluído automaticamente)"`
	Nota         string            `json:"nota"`
}

type PedidoLGPDEntrada struct {
	EmpresaID   string `json:"empresa_id" format:"uuid"`
	Tipo        string `json:"tipo" enum:"exportacao,exclusao"`
	Solicitante string `json:"solicitante" minLength:"3" maxLength:"120" doc:"Solicitante (nome ou função); nunca CPF"`
	Motivo      string `json:"motivo" minLength:"10" maxLength:"300"`
}

type AndamentoLGPDEntrada struct {
	Estado   string `json:"estado" enum:"em_andamento,concluido,recusado"`
	Resposta string `json:"resposta" maxLength:"600" required:"false"`
	Motivo   string `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) LGPD(ctx context.Context, retencaoDias int) (LGPDPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return LGPDPlataforma{}, err
	}
	if retencaoDias == 0 {
		retencaoDias = retencaoPadrao
	}
	if retencaoDias < retencaoMinima || retencaoDias > retencaoMaxima {
		return LGPDPlataforma{}, apperr.Invalid(map[string]string{"dias": "De 30 a 1825 dias."})
	}
	out := LGPDPlataforma{Pedidos: []PedidoLGPD{}, Retencao: []EmpresaRetencao{}, RetencaoDias: retencaoDias,
		Nota: "Nada é exportado nem excluído por esta tela. Excluir dados de uma empresa é irreversível e depende da sua decisão, pedido a pedido."}
	agora := s.Now()
	abertas := map[uuid.UUID]bool{}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, empresa_id, empresa_nome, tipo, solicitante, estado, prazo_em, resposta, criado_por, criado_em, concluido_em
			FROM plataforma_lgpd_pedidos ORDER BY (estado IN ('concluido', 'recusado')), prazo_em, id LIMIT 200`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var p PedidoLGPD
			if err := rows.Scan(&p.ID, &p.EmpresaID, &p.Empresa, &p.Tipo, &p.Solicitante, &p.Estado, &p.PrazoEm, &p.Resposta, &p.CriadoPor, &p.CriadoEm, &p.ConcluidoEm); err != nil {
				rows.Close()
				return err
			}
			if p.Estado == "aberto" || p.Estado == "em_andamento" {
				out.Abertos++
				if p.Tipo == "exclusao" {
					abertas[p.EmpresaID] = true
				}
				if agora.After(p.PrazoEm) {
					p.Vencido = true
					out.Vencidos++
				}
			}
			out.Pedidos = append(out.Pedidos, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		er, err := tx.Query(ctx, `SELECT id, nome, situacao_em FROM app_console_tenants() WHERE situacao = 'cancelada' AND situacao_em IS NOT NULL AND situacao_em < $1 ORDER BY situacao_em LIMIT 200`,
			agora.AddDate(0, 0, -retencaoDias))
		if err != nil {
			return err
		}
		defer er.Close()
		for er.Next() {
			var e EmpresaRetencao
			if err := er.Scan(&e.EmpresaID, &e.Empresa, &e.CanceladaEm); err != nil {
				return err
			}
			e.Dias = int(agora.Sub(e.CanceladaEm).Hours() / 24)
			e.Pedido = abertas[e.EmpresaID]
			out.Retencao = append(out.Retencao, e)
		}
		return er.Err()
	})
	if err != nil {
		return out, err
	}
	s.auditarLeitura(ctx, d, "lgpd")
	return out, nil
}

func (s *Service) RegistrarPedidoLGPD(ctx context.Context, in PedidoLGPDEntrada) (PedidoLGPD, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return PedidoLGPD{}, err
	}
	in.Solicitante = trim(in.Solicitante)
	erros := apperr.Fields{}
	empresa, e := uuid.Parse(in.EmpresaID)
	if e != nil {
		erros["empresa_id"] = "Empresa inválida."
	}
	if in.Tipo != "exportacao" && in.Tipo != "exclusao" {
		erros["tipo"] = "Escolha exportação ou exclusão."
	}
	if n := len([]rune(in.Solicitante)); n < 3 || n > 120 {
		erros["solicitante"] = "De 3 a 120 caracteres."
	}
	in.Motivo = exigirMotivo(erros, in.Motivo)
	if len(erros) > 0 {
		return PedidoLGPD{}, apperr.Invalid(erros)
	}
	p := PedidoLGPD{ID: uuid.Must(uuid.NewV7()), EmpresaID: empresa, Tipo: in.Tipo, Solicitante: in.Solicitante, Estado: "aberto", CriadoPor: d.Email, CriadoEm: s.Now()}
	p.PrazoEm = p.CriadoEm.Add(prazoLGPD)
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		info, err := s.infoEmpresas(ctx, tx)
		if err != nil {
			return err
		}
		emp, ok := info[empresa]
		if !ok {
			return naoEncontrado()
		}
		p.Empresa = emp.Nome
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_lgpd_pedidos (id, empresa_id, empresa_nome, tipo, solicitante, prazo_em, criado_por, criado_em, atualizado_em)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$8)`, p.ID, empresa, emp.Nome, p.Tipo, p.Solicitante, p.PrazoEm, d.Email, p.CriadoEm); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "lgpd.registrar", AlvoTipo: "empresa", EmpresaID: empresa, AlvoNome: emp.Nome, Motivo: in.Motivo, Dados: map[string]any{"tipo": p.Tipo, "pedido": p.ID}})
	})
	return p, err
}

func (s *Service) AndamentoPedidoLGPD(ctx context.Context, id uuid.UUID, in AndamentoLGPDEntrada) (PedidoLGPD, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return PedidoLGPD{}, err
	}
	in.Resposta = trim(in.Resposta)
	erros := apperr.Fields{}
	if in.Estado != "em_andamento" && in.Estado != "concluido" && in.Estado != "recusado" {
		erros["estado"] = "Escolha em andamento, concluído ou recusado."
	}
	if len([]rune(in.Resposta)) > 600 {
		erros["resposta"] = "No máximo 600 caracteres."
	}
	if in.Estado == "recusado" && len([]rune(in.Resposta)) < 10 {
		erros["resposta"] = "Explique por que o pedido foi recusado."
	}
	in.Motivo = exigirMotivo(erros, in.Motivo)
	if len(erros) > 0 {
		return PedidoLGPD{}, apperr.Invalid(erros)
	}
	var p PedidoLGPD
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var antes string
		err := tx.QueryRow(ctx, `SELECT empresa_id, empresa_nome, tipo, estado FROM plataforma_lgpd_pedidos WHERE id = $1 FOR UPDATE`, id).Scan(&p.EmpresaID, &p.Empresa, &p.Tipo, &antes)
		if err == pgx.ErrNoRows {
			return naoEncontrado()
		}
		if err != nil {
			return err
		}
		if antes == "concluido" || antes == "recusado" {
			return apperr.Conflict("Este pedido já foi encerrado.")
		}
		if err := tx.QueryRow(ctx, `UPDATE plataforma_lgpd_pedidos SET estado = $2, resposta = CASE WHEN $3 = '' THEN resposta ELSE $3 END, atualizado_em = now(),
			concluido_em = CASE WHEN $2 IN ('concluido', 'recusado') THEN now() ELSE NULL END WHERE id = $1
			RETURNING id, solicitante, estado, prazo_em, resposta, criado_por, criado_em, concluido_em`, id, in.Estado, in.Resposta).
			Scan(&p.ID, &p.Solicitante, &p.Estado, &p.PrazoEm, &p.Resposta, &p.CriadoPor, &p.CriadoEm, &p.ConcluidoEm); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "lgpd.andamento", AlvoTipo: "empresa", EmpresaID: p.EmpresaID, AlvoNome: p.Empresa, Motivo: in.Motivo, Dados: map[string]any{"pedido": id, "antes": antes, "depois": in.Estado}})
	})
	return p, err
}

// ---------- Quem acessou o quê pelo console ----------

type AcessosConsole struct {
	Itens  []RegistroAuditoria `json:"itens"`
	Total  int                 `json:"total"`
	Pagina int                 `json:"pagina"`
	PorPag int                 `json:"por_pagina"`
	Nota   string              `json:"nota"`
}

// Acessos lista o que o dono fez que toca uma empresa (ficha, ação, nota, pedido de LGPD, fila reprocessada), com quem, quando e o motivo.
// É o relatório que responde «quem mexeu nos dados desta empresa pelo console». Leituras de tela (sem empresa) ficam fora.
func (s *Service) Acessos(ctx context.Context, empresa uuid.UUID, dias, pagina, porPagina int) (AcessosConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return AcessosConsole{}, err
	}
	if dias < 1 || dias > 3650 {
		dias = 90
	}
	// SysTx: fora do tenant, padrão fixo.
	jan := db.NovaJanela(pagina, porPagina, 50, maxAcessosPorPagina)
	pagina, porPagina = jan.Page, jan.Per
	out := AcessosConsole{Itens: []RegistroAuditoria{}, Pagina: pagina, PorPag: porPagina,
		Nota: "Tudo o que o dono fez no console e envolve uma empresa. Entradas e leituras de tela sem empresa ficam no registro de auditoria geral."}
	var alvo *uuid.UUID
	if empresa != uuid.Nil {
		alvo = &empresa
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_auditoria WHERE empresa_id IS NOT NULL AND ($1::uuid IS NULL OR empresa_id = $1) AND ocorrido_em >= now() - make_interval(days => $2)`, alvo, dias).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(3)
		rows, err := tx.Query(ctx, `SELECT id, ocorrido_em, ator_email, acao, alvo_tipo, empresa_id, alvo_nome, motivo, dados, ip FROM plataforma_auditoria
			WHERE empresa_id IS NOT NULL AND ($1::uuid IS NULL OR empresa_id = $1) AND ocorrido_em >= now() - make_interval(days => $2)
			ORDER BY ocorrido_em DESC, id DESC`+limite, append([]any{alvo, dias}, argsJ...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RegistroAuditoria
			var dados []byte
			if err := rows.Scan(&r.ID, &r.Quando, &r.Quem, &r.Acao, &r.AlvoTipo, &r.EmpresaID, &r.Alvo, &r.Motivo, &dados, &r.IP); err != nil {
				return err
			}
			r.Dados = dados
			r.AcaoNome = rotuloslog.NomeConsole(r.Acao)
			out.Itens = append(out.Itens, r)
		}
		return rows.Err()
	})
	if err != nil {
		return out, err
	}
	s.auditarLeitura(ctx, d, "lgpd-acessos")
	return out, nil
}
