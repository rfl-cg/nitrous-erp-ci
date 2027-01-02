package plataforma

import (
	"context"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/texto"
)

// ---------- Suporte (CD-14): a fila de «Reportar problema» ----------
// Os chamados são da empresa (suporte_chamados, com tenant_id e RLS): quem reporta vê só os próprios, com as respostas. O console lê e responde
// pelas funções app_console_suporte_* e só devolve o que a empresa escreveu; o e-mail de quem reportou não vai para a tela (a resposta sai por e-mail).

const (
	maxChamadosPorDia = 20
	maxTextoSuporte   = 4000
)

var reOrigem = regexp.MustCompile(`^[a-zA-Z0-9-]{0,40}$`)

// ----- lado da empresa -----

type MensagemSuporte struct {
	Autor  string    `json:"autor" enum:"empresa,plataforma"`
	Nome   string    `json:"nome"`
	Texto  string    `json:"texto"`
	Quando time.Time `json:"quando"`
}

type ChamadoEmpresa struct {
	ID        uuid.UUID         `json:"id"`
	Numero    int64             `json:"numero"`
	Assunto   string            `json:"assunto"`
	Estado    string            `json:"estado" enum:"aberto,respondido,resolvido"`
	CriadoEm  time.Time         `json:"criado_em"`
	Mensagens []MensagemSuporte `json:"mensagens"`
}

type EntradaChamado struct {
	Mensagem string `json:"mensagem" minLength:"3" maxLength:"4000" doc:"O que aconteceu"`
	OrigemID string `json:"origem_id,omitempty" maxLength:"40" doc:"Código do relato no navegador: reenviar o mesmo relato não abre outro chamado"`
}

func (s *Service) usuarioDaSessao(ctx context.Context) (authctx.Principal, error) {
	p, ok := authctx.From(ctx)
	if !ok || p.Tipo != "usuario" || p.UserID == uuid.Nil || p.TenantID == uuid.Nil {
		return p, apperr.Forbidden("Somente um usuário conectado pode contatar o suporte.")
	}
	return p, nil
}

func assuntoDe(msg string) string {
	return texto.Reticencias(strings.TrimSpace(strings.SplitN(strings.TrimSpace(msg), "\n", 2)[0]), 80)
}

// AbrirChamado grava o relato da pessoa logada na fila da plataforma. Aberto uma vez por origem_id; no máximo 20 por dia por pessoa.
func (s *Service) AbrirChamado(ctx context.Context, in EntradaChamado) (ChamadoEmpresa, error) {
	p, err := s.usuarioDaSessao(ctx)
	if err != nil {
		return ChamadoEmpresa{}, err
	}
	texto := trim(in.Mensagem)
	if n := len([]rune(texto)); n < 3 || n > maxTextoSuporte {
		return ChamadoEmpresa{}, apperr.Invalid(map[string]string{"mensagem": "Informe um texto de 3 a 4000 caracteres."})
	}
	if !reOrigem.MatchString(in.OrigemID) {
		return ChamadoEmpresa{}, apperr.Invalid(map[string]string{"origem_id": "Código inválido."})
	}
	var out ChamadoEmpresa
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// Serializa os relatos da mesma pessoa: sem isto, pedidos em paralelo contariam o limite ao mesmo tempo.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, p.UserID.String()); err != nil {
			return err
		}
		if in.OrigemID != "" {
			ja, dono, err := chamadoPorOrigem(ctx, tx, in.OrigemID)
			if err != nil {
				return err
			}
			if ja != nil {
				if dono != p.UserID {
					return apperr.Conflict("Este código de relato já foi usado.")
				}
				out = *ja
				return nil
			}
		}
		var hoje int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM suporte_chamados WHERE user_id = $1 AND created_at >= now() - interval '24 hours'`, p.UserID).Scan(&hoje); err != nil {
			return err
		}
		if hoje >= maxChamadosPorDia {
			return apperr.Conflict("Você já enviou muitos relatos hoje. Aguarde a nossa resposta.")
		}
		var nome, email string
		if err := tx.QueryRow(ctx, `SELECT nome, email FROM users WHERE id = $1`, p.UserID).Scan(&nome, &email); err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		out = ChamadoEmpresa{ID: id, Assunto: assuntoDe(texto), Estado: "aberto"}
		if err := tx.QueryRow(ctx, `INSERT INTO suporte_chamados (id, tenant_id, user_id, autor_nome, autor_email, origem_id, assunto)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6) RETURNING numero, created_at`, id, p.UserID, nome, email, in.OrigemID, out.Assunto).Scan(&out.Numero, &out.CriadoEm); err != nil {
			return db.UnicaEmConflito(err, "Este código de relato já foi usado.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO suporte_mensagens (id, tenant_id, chamado_id, autor, autor_nome, texto) VALUES ($1, app_tenant(), $2, 'empresa', $3, $4)`,
			uuid.Must(uuid.NewV7()), id, nome, texto); err != nil {
			return err
		}
		out.Mensagens = []MensagemSuporte{{Autor: "empresa", Nome: nome, Texto: texto, Quando: out.CriadoEm}}
		// o texto do relato fica só na conversa: o histórico leva o número (REG-06A)
		return audit.Log(ctx, tx, "chamado_suporte", id, "aberto", map[string]any{"numero": out.Numero})
	})
	return out, err
}

// chamadoPorOrigem busca pelo mesmo critério do índice único (empresa, origem_id) e devolve também quem abriu.
func chamadoPorOrigem(ctx context.Context, tx pgx.Tx, origem string) (*ChamadoEmpresa, uuid.UUID, error) {
	var id, user uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id, user_id FROM suporte_chamados WHERE tenant_id = app_tenant() AND origem_id = $1`, origem).Scan(&id, &user)
	if err == pgx.ErrNoRows {
		return nil, uuid.Nil, nil
	}
	if err != nil {
		return nil, uuid.Nil, err
	}
	l, err := chamadosDaPessoa(ctx, tx, user, &id)
	if err != nil || len(l) == 0 {
		return nil, uuid.Nil, err
	}
	return &l[0], user, nil
}

func chamadosDaPessoa(ctx context.Context, tx pgx.Tx, user uuid.UUID, so *uuid.UUID) ([]ChamadoEmpresa, error) {
	rows, err := tx.Query(ctx, `SELECT id, numero, assunto, estado, created_at FROM suporte_chamados
		WHERE user_id = $1 AND ($2::uuid IS NULL OR id = $2) ORDER BY created_at DESC LIMIT 20`, user, so)
	if err != nil {
		return nil, err
	}
	var out []ChamadoEmpresa
	idx := map[uuid.UUID]int{}
	ids := []uuid.UUID{}
	for rows.Next() {
		var c ChamadoEmpresa
		if err := rows.Scan(&c.ID, &c.Numero, &c.Assunto, &c.Estado, &c.CriadoEm); err != nil {
			rows.Close()
			return nil, err
		}
		c.Mensagens = []MensagemSuporte{}
		idx[c.ID] = len(out)
		ids = append(ids, c.ID)
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return out, err
	}
	mr, err := tx.Query(ctx, `SELECT chamado_id, autor, autor_nome, texto, created_at FROM suporte_mensagens WHERE chamado_id = ANY($1) ORDER BY created_at, id`, ids)
	if err != nil {
		return nil, err
	}
	defer mr.Close()
	for mr.Next() {
		var cid uuid.UUID
		var m MensagemSuporte
		if err := mr.Scan(&cid, &m.Autor, &m.Nome, &m.Texto, &m.Quando); err != nil {
			return nil, err
		}
		out[idx[cid]].Mensagens = append(out[idx[cid]].Mensagens, m)
	}
	return out, mr.Err()
}

// MeusChamados lista os chamados da própria pessoa, com as respostas da plataforma.
func (s *Service) MeusChamados(ctx context.Context) ([]ChamadoEmpresa, error) {
	p, err := s.usuarioDaSessao(ctx)
	if err != nil {
		return nil, err
	}
	out := []ChamadoEmpresa{}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := chamadosDaPessoa(ctx, tx, p.UserID, nil)
		if l != nil {
			out = l
		}
		return err
	})
	return out, err
}

// ----- lado do console -----

type ChamadoResumo struct {
	ID           uuid.UUID `json:"id"`
	Numero       int64     `json:"numero"`
	EmpresaID    uuid.UUID `json:"empresa_id"`
	Empresa      string    `json:"empresa"`
	Assunto      string    `json:"assunto"`
	Estado       string    `json:"estado" enum:"aberto,respondido,resolvido"`
	Autor        string    `json:"autor"`
	CriadoEm     time.Time `json:"criado_em"`
	AtualizadoEm time.Time `json:"atualizado_em"`
	Mensagens    int       `json:"mensagens"`
}

type FilaSuporte struct {
	Abertos     int             `json:"abertos"`
	Respondidos int             `json:"respondidos"`
	Resolvidos  int             `json:"resolvidos"`
	Itens       []ChamadoResumo `json:"itens"`
}

type ChamadoDetalhe struct {
	ChamadoResumo
	Conversa []MensagemSuporte `json:"conversa"`
}

func (s *Service) FilaSuporte(ctx context.Context, estado string) (FilaSuporte, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return FilaSuporte{}, err
	}
	out := FilaSuporte{Itens: []ChamadoResumo{}}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		info, err := s.infoEmpresas(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, numero, empresa_id, assunto, estado, autor_nome, created_at, atualizado_em, mensagens FROM app_console_suporte_listar('', 200)`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c ChamadoResumo
			if err := rows.Scan(&c.ID, &c.Numero, &c.EmpresaID, &c.Assunto, &c.Estado, &c.Autor, &c.CriadoEm, &c.AtualizadoEm, &c.Mensagens); err != nil {
				return err
			}
			c.Empresa = info[c.EmpresaID].Nome
			switch c.Estado {
			case "aberto":
				out.Abertos++
			case "respondido":
				out.Respondidos++
			default:
				out.Resolvidos++
			}
			if estado == "" || estado == c.Estado {
				out.Itens = append(out.Itens, c)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return out, err
	}
	s.auditarLeitura(ctx, d, "suporte")
	return out, nil
}

func (s *Service) chamado(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ChamadoDetalhe, string, error) {
	var c ChamadoDetalhe
	var email string
	err := tx.QueryRow(ctx, `SELECT id, numero, empresa_id, assunto, estado, autor_nome, autor_email, created_at FROM app_console_suporte_chamado($1)`, id).
		Scan(&c.ID, &c.Numero, &c.EmpresaID, &c.Assunto, &c.Estado, &c.Autor, &email, &c.CriadoEm)
	if err == pgx.ErrNoRows {
		return c, "", naoEncontrado()
	}
	if err != nil {
		return c, "", err
	}
	c.AtualizadoEm = c.CriadoEm
	c.Conversa = []MensagemSuporte{}
	info, err := s.infoEmpresas(ctx, tx)
	if err != nil {
		return c, "", err
	}
	c.Empresa = info[c.EmpresaID].Nome
	rows, err := tx.Query(ctx, `SELECT autor, autor_nome, texto, created_at FROM app_console_suporte_mensagens($1)`, id)
	if err != nil {
		return c, "", err
	}
	defer rows.Close()
	for rows.Next() {
		var m MensagemSuporte
		if err := rows.Scan(&m.Autor, &m.Nome, &m.Texto, &m.Quando); err != nil {
			return c, "", err
		}
		c.Conversa = append(c.Conversa, m)
	}
	c.Mensagens = len(c.Conversa)
	if n := len(c.Conversa); n > 0 {
		c.AtualizadoEm = c.Conversa[n-1].Quando
	}
	return c, email, rows.Err()
}

func (s *Service) Chamado(ctx context.Context, id uuid.UUID) (ChamadoDetalhe, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ChamadoDetalhe{}, err
	}
	var c ChamadoDetalhe
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		c, _, err = s.chamado(ctx, tx, id)
		return err
	})
	if err != nil {
		return c, err
	}
	s.auditarLeitura(ctx, d, "suporte")
	return c, nil
}

type RespostaSuporteEntrada struct {
	Texto string `json:"texto" minLength:"2" maxLength:"4000"`
}

// ResponderChamado grava a resposta da plataforma, marca o chamado como respondido, avisa quem reportou por e-mail e audita.
func (s *Service) ResponderChamado(ctx context.Context, id uuid.UUID, in RespostaSuporteEntrada) (ChamadoDetalhe, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ChamadoDetalhe{}, err
	}
	texto := trim(in.Texto)
	if n := len([]rune(texto)); n < 2 || n > maxTextoSuporte {
		return ChamadoDetalhe{}, apperr.Invalid(map[string]string{"texto": "Informe um texto de 2 a 4000 caracteres."})
	}
	var out ChamadoDetalhe
	var para, assunto string
	var numero int64
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var empresa uuid.UUID
		var nome string
		err := tx.QueryRow(ctx, `SELECT empresa_id, autor_email, autor_nome, assunto, numero FROM app_console_suporte_responder($1, $2, $3, $4)`,
			id, uuid.Must(uuid.NewV7()), texto, "Suporte Nitrous").Scan(&empresa, &para, &nome, &assunto, &numero)
		if err == pgx.ErrNoRows {
			return naoEncontrado()
		}
		if err != nil {
			return err
		}
		if err := s.auditarTx(ctx, tx, d, Acao{Nome: "suporte.responder", AlvoTipo: "chamado", EmpresaID: empresa, AlvoNome: "Chamado #" + strconv.Itoa(int(numero)), Motivo: "Resposta ao chamado «" + assunto + "»"}); err != nil {
			return err
		}
		out, _, err = s.chamado(ctx, tx, id)
		return err
	})
	if err != nil {
		return out, err
	}
	s.avisarResposta(ctx, para, numero, assunto, texto)
	return out, nil
}

func (s *Service) avisarResposta(ctx context.Context, para string, numero int64, assunto, texto string) {
	if s.mail == nil || !s.mail.Ativo() || para == "" {
		return
	}
	ctx = context.WithoutCancel(ctx)
	jobs.Go(ctx, "console: e-mail da resposta de suporte", func() {
		ctx, cancela := context.WithTimeout(ctx, 30*time.Second)
		defer cancela()
		corpo := "Olá.\n\nRespondemos ao seu relato #" + strconv.Itoa(int(numero)) + " («" + assunto + "»):\n\n" + texto + "\n\n— Suporte Nitrous ERP\n"
		if err := s.mail.Enviar(ctx, mail.Msg{Para: para, Assunto: "Resposta ao seu relato #" + strconv.Itoa(int(numero)) + " no Nitrous ERP", Corpo: corpo}); err != nil {
			slog.ErrorContext(ctx, "console: e-mail da resposta de suporte", "err", err)
		}
	})
}

type ResolverChamadoEntrada struct {
	Resolvido bool `json:"resolvido" doc:"Verdadeiro encerra o chamado; falso o reabre"`
}

func (s *Service) ResolverChamado(ctx context.Context, id uuid.UUID, in ResolverChamadoEntrada) (ChamadoDetalhe, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ChamadoDetalhe{}, err
	}
	var out ChamadoDetalhe
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var empresa uuid.UUID
		var assunto string
		var numero int64
		err := tx.QueryRow(ctx, `SELECT empresa_id, assunto, numero FROM app_console_suporte_resolver($1, $2)`, id, in.Resolvido).Scan(&empresa, &assunto, &numero)
		if err == pgx.ErrNoRows {
			return naoEncontrado()
		}
		if err != nil {
			return err
		}
		acao := "suporte.reabrir"
		if in.Resolvido {
			acao = "suporte.resolver"
		}
		if err := s.auditarTx(ctx, tx, d, Acao{Nome: acao, AlvoTipo: "chamado", EmpresaID: empresa, AlvoNome: "Chamado #" + strconv.Itoa(int(numero)), Motivo: "Chamado «" + assunto + "»"}); err != nil {
			return err
		}
		out, _, err = s.chamado(ctx, tx, id)
		return err
	})
	return out, err
}
