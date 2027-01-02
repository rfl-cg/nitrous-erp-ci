package plataforma

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// ---------- Termos de uso e privacidade (CD-46) ----------
// O dono publica o texto em versões; cada usuário registra o próprio aceite no ERP. Sem versão publicada nada muda em lugar nenhum.
// O aviso não trava o uso do sistema. Aceitar é ato da pessoa: não há ferramenta MCP.

type termoVigente struct {
	ID      uuid.UUID
	Versao  int
	Titulo  string
	Texto   string
	Publico time.Time
}

// TermoPendente é a versão vigente que a pessoa ainda não aceitou.
type TermoPendente struct {
	ID          uuid.UUID `json:"id"`
	Versao      int       `json:"versao"`
	Titulo      string    `json:"titulo"`
	Texto       string    `json:"texto"`
	PublicadoEm time.Time `json:"publicado_em"`
}

type TermosPendentes struct {
	Pendente *TermoPendente `json:"pendente,omitempty" doc:"Ausente quando não há versão publicada ou ela já foi aceita"`
}

type VersaoDosTermos struct {
	ID           uuid.UUID  `json:"id"`
	Versao       int        `json:"versao"`
	Titulo       string     `json:"titulo"`
	Texto        string     `json:"texto"`
	PublicadoEm  time.Time  `json:"publicado_em"`
	PublicadoPor string     `json:"publicado_por"`
	RetiradoEm   *time.Time `json:"retirado_em,omitempty"`
	Aceites      int        `json:"aceites"`
}

type TermosConsole struct {
	Versoes []VersaoDosTermos `json:"versoes" doc:"Da mais nova para a mais antiga"`
}

type PublicarTermosEntrada struct {
	Titulo string `json:"titulo" maxLength:"120"`
	Texto  string `json:"texto" maxLength:"60000"`
	Motivo string `json:"motivo" maxLength:"300"`
}

// vigente é a maior versão não retirada, em cache curto: abrir o ERP não consulta o banco a cada vez. nil = nada publicado.
func (s *Service) vigente(ctx context.Context) (*termoVigente, error) {
	s.mu.Lock()
	if !s.termosT.IsZero() && s.Now().Sub(s.termosT) >= 0 && s.Now().Sub(s.termosT) < validadeBloqueadas {
		v := s.termos
		s.mu.Unlock()
		return v, nil
	}
	s.mu.Unlock()
	v := &termoVigente{}
	err := s.db.Sys.QueryRow(ctx, `SELECT id, versao, titulo, texto, publicado_em FROM plataforma_termos WHERE retirado_em IS NULL ORDER BY versao DESC LIMIT 1`).
		Scan(&v.ID, &v.Versao, &v.Titulo, &v.Texto, &v.Publico)
	if errors.Is(err, pgx.ErrNoRows) {
		v, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.termos, s.termosT = v, s.Now()
	s.mu.Unlock()
	return v, nil
}

func (s *Service) esquecerTermos() {
	s.mu.Lock()
	s.termosT = time.Time{}
	s.mu.Unlock()
}

// pessoaQueAceita é o usuário do ERP logado como ele mesmo: nem chave de API, nem agente, nem contador, nem acesso de suporte.
func pessoaQueAceita(ctx context.Context) (authctx.Principal, bool) {
	p, ok := authctx.From(ctx)
	return p, ok && p.Tipo == "usuario" && p.Suporte == nil && p.TenantID != uuid.Nil && p.UserID != uuid.Nil
}

// TermosPendentes diz o que a pessoa logada ainda precisa aceitar.
func (s *Service) TermosPendentes(ctx context.Context) (TermosPendentes, error) {
	p, ok := pessoaQueAceita(ctx)
	if !ok {
		return TermosPendentes{}, nil
	}
	v, err := s.vigente(ctx)
	if err != nil || v == nil {
		return TermosPendentes{}, err
	}
	var aceitou bool
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM termos_aceites WHERE user_id = $1 AND termo_id = $2)`, p.UserID, v.ID).Scan(&aceitou)
	})
	if err != nil || aceitou {
		return TermosPendentes{}, err
	}
	return TermosPendentes{Pendente: &TermoPendente{ID: v.ID, Versao: v.Versao, Titulo: v.Titulo, Texto: v.Texto, PublicadoEm: v.Publico}}, nil
}

// AceitarTermos grava o aceite da versão vigente; repetir não muda o primeiro registro.
func (s *Service) AceitarTermos(ctx context.Context, id uuid.UUID) error {
	p, ok := pessoaQueAceita(ctx)
	if !ok {
		return apperr.Forbidden("Somente o próprio usuário pode aceitar os termos.")
	}
	v, err := s.vigente(ctx)
	if err != nil {
		return err
	}
	if v == nil || v.ID != id {
		return apperr.Conflict("Os termos foram atualizados. Recarregue a tela e confira o texto atual.")
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO termos_aceites (user_id, termo_id, aceito_em, ip, navegador) VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
			p.UserID, v.ID, s.Now(), authctx.IP(ctx), authctx.UserAgent(ctx))
		return err
	})
}

func (s *Service) TermosDoConsole(ctx context.Context) (TermosConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return TermosConsole{}, err
	}
	out := TermosConsole{Versoes: []VersaoDosTermos{}}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT t.id, t.versao, t.titulo, t.texto, t.publicado_em, t.publicado_por, t.retirado_em,
				(SELECT count(a.termo_id) FROM termos_aceites a WHERE a.termo_id = t.id)::int
			FROM plataforma_termos t ORDER BY t.versao DESC LIMIT 50`)
		if err != nil {
			return err
		}
		var v VersaoDosTermos
		_, err = pgx.ForEachRow(rows, []any{&v.ID, &v.Versao, &v.Titulo, &v.Texto, &v.PublicadoEm, &v.PublicadoPor, &v.RetiradoEm, &v.Aceites}, func() error {
			out.Versoes = append(out.Versoes, v)
			return nil
		})
		return err
	})
	if err != nil {
		return out, err
	}
	s.auditarLeitura(ctx, d, "termos")
	return out, nil
}

// PublicarTermos cria a próxima versão. A partir daí cada usuário do ERP é chamado a aceitar.
func (s *Service) PublicarTermos(ctx context.Context, in PublicarTermosEntrada) (TermosConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return TermosConsole{}, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	titulo, corpo := strings.TrimSpace(in.Titulo), strings.TrimSpace(in.Texto)
	if titulo == "" || utf8.RuneCountInString(titulo) > 120 {
		f.Add("titulo", "Informe o título, com no máximo 120 caracteres.")
	}
	if corpo == "" || utf8.RuneCountInString(corpo) > 60000 {
		f.Add("texto", "Informe o texto, com no máximo 60.000 caracteres.")
	}
	f.SemControle("titulo", titulo)
	if err := f.Err(); err != nil {
		return TermosConsole{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var versao int
		// a versão é UNIQUE: duas publicações ao mesmo tempo não gravam o mesmo número
		if err := tx.QueryRow(ctx, `INSERT INTO plataforma_termos (id, versao, titulo, texto, publicado_em, publicado_por)
			SELECT $1, COALESCE(max(versao), 0) + 1, $2, $3, $4, $5 FROM plataforma_termos RETURNING versao`,
			uuid.Must(uuid.NewV7()), titulo, corpo, s.Now(), d.Email).Scan(&versao); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "termos.publicar", AlvoTipo: "termos", AlvoNome: "versão " + strconv.Itoa(versao), Motivo: motivo})
	})
	if err != nil {
		return TermosConsole{}, err
	}
	s.esquecerTermos()
	return s.TermosDoConsole(ctx)
}

// RetirarTermos deixa de apresentar uma versão publicada (os aceites já registrados continuam guardados).
func (s *Service) RetirarTermos(ctx context.Context, id uuid.UUID, motivo string) (TermosConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return TermosConsole{}, err
	}
	if motivo, err = motivoObrigatorio(motivo); err != nil {
		return TermosConsole{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var versao int
		err := tx.QueryRow(ctx, `UPDATE plataforma_termos SET retirado_em = $2 WHERE id = $1 AND retirado_em IS NULL RETURNING versao`, id, s.Now()).Scan(&versao)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Versão publicada")
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "termos.retirar", AlvoTipo: "termos", AlvoNome: "versão " + strconv.Itoa(versao), Motivo: motivo})
	})
	if err != nil {
		return TermosConsole{}, err
	}
	s.esquecerTermos()
	return s.TermosDoConsole(ctx)
}

type RetirarTermosEntrada struct {
	Motivo string `json:"motivo" maxLength:"300"`
}
