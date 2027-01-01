package plataforma

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// ---------- Prazos da plataforma (CD-45 e CD-46) ----------
// Um registro só para os dois assuntos: «chave» (certificado, token ou senha de serviço, com a validade) e «obrigacao» (o que o dono
// precisa cumprir numa data). O dono digita tudo; o segredo em si nunca é gravado. Quem está vencido ou dentro do aviso entra nos
// alertas do console (visão geral, resumo diário e e-mail de alerta).

const (
	prazoChave     = "chave"
	prazoObrigacao = "obrigacao"
	// áreas dos alertas: cada uma leva à própria tela
	areaChaves     = "chaves"
	areaObrigacoes = "obrigacoes"
)

var mesesDaRepeticao = map[string]int{"": 0, "mensal": 1, "trimestral": 3, "anual": 12}

type Prazo struct {
	ID          uuid.UUID  `json:"id"`
	Tipo        string     `json:"tipo" enum:"chave,obrigacao"`
	Titulo      string     `json:"titulo"`
	Local       string     `json:"local" doc:"Onde a chave é usada ou quem cumpre a obrigação"`
	Observacao  string     `json:"observacao"`
	VenceEm     string     `json:"vence_em" format:"date"`
	Repete      string     `json:"repete" enum:",mensal,trimestral,anual"`
	AvisoDias   int        `json:"aviso_dias"`
	Dias        int        `json:"dias" doc:"Dias até o vencimento; negativo = vencido"`
	Situacao    string     `json:"situacao" enum:"vencido,proximo,em_dia,concluido"`
	ConcluidoEm *time.Time `json:"concluido_em,omitempty"`
}

type PrazoEntrada struct {
	Tipo       string `json:"tipo" enum:"chave,obrigacao"`
	Titulo     string `json:"titulo" maxLength:"120"`
	Local      string `json:"local,omitempty" maxLength:"200"`
	Observacao string `json:"observacao,omitempty" maxLength:"500"`
	VenceEm    string `json:"vence_em" doc:"AAAA-MM-DD"`
	Repete     string `json:"repete,omitempty" enum:",mensal,trimestral,anual"`
	AvisoDias  int    `json:"aviso_dias" minimum:"0" maximum:"365"`
	Motivo     string `json:"motivo" maxLength:"300"`
}

type PrazoAcaoEntrada struct {
	Motivo string `json:"motivo" maxLength:"300"`
	// VenceEm confirma o que a pessoa viu: concluir duas vezes a mesma ocorrência não pula um mês.
	VenceEm string `json:"vence_em,omitempty" doc:"Vencimento que está na tela; recusa se já mudou"`
}

const colunasPrazo = `id, tipo, titulo, local, observacao, vence_em, repete, aviso_dias, concluido_em`

func (s *Service) lerPrazos(ctx context.Context, tx pgx.Tx, tipo string) ([]Prazo, error) {
	rows, err := tx.Query(ctx, `SELECT `+colunasPrazo+` FROM plataforma_prazos WHERE $1 = '' OR tipo = $1
		ORDER BY concluido_em IS NOT NULL, vence_em, titulo, id LIMIT 500`, tipo)
	if err != nil {
		return nil, err
	}
	hoje := br.DiaEmBrasilia(s.Now())
	out := []Prazo{}
	var p Prazo
	var vence time.Time
	_, err = pgx.ForEachRow(rows, []any{&p.ID, &p.Tipo, &p.Titulo, &p.Local, &p.Observacao, &vence, &p.Repete, &p.AvisoDias, &p.ConcluidoEm}, func() error {
		x := p
		x.VenceEm = vence.Format(br.LayoutData)
		x.Dias = int(br.DiaCivil(vence).Sub(hoje).Hours() / 24)
		switch {
		case x.ConcluidoEm != nil:
			x.Situacao = "concluido"
		case x.Dias < 0:
			x.Situacao = "vencido"
		case x.Dias <= x.AvisoDias:
			x.Situacao = "proximo"
		default:
			x.Situacao = "em_dia"
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

// Prazos lista as chaves, as obrigações ou as duas.
func (s *Service) Prazos(ctx context.Context, tipo string) ([]Prazo, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return nil, err
	}
	var out []Prazo
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { out, e = s.lerPrazos(ctx, tx, tipo); return }); err != nil {
		return nil, err
	}
	s.auditarLeitura(ctx, d, "prazos")
	return out, nil
}

type prazoConferido struct {
	PrazoEntrada
	vence time.Time
}

func conferirPrazo(in PrazoEntrada) (prazoConferido, error) {
	f := apperr.Fields{}
	out := prazoConferido{PrazoEntrada: in}
	out.Motivo = exigirMotivo(f, in.Motivo)
	out.Titulo, out.Local, out.Observacao = strings.TrimSpace(in.Titulo), strings.TrimSpace(in.Local), strings.TrimSpace(in.Observacao)
	if out.Titulo == "" {
		f.Add("titulo", "Informe o nome.")
	} else if utf8.RuneCountInString(out.Titulo) > 120 {
		f.Add("titulo", "Use no máximo 120 caracteres.")
	}
	if in.Tipo != prazoChave && in.Tipo != prazoObrigacao {
		f.Add("tipo", "Tipo inválido.")
	}
	if _, ok := mesesDaRepeticao[in.Repete]; !ok {
		f.Add("repete", "Repetição inválida.")
	}
	if in.AvisoDias < 0 || in.AvisoDias > 365 {
		f.Add("aviso_dias", "Informe de 0 a 365 dias.")
	}
	out.vence, _ = br.ParseData(f, "vence_em", in.VenceEm)
	f.SemControle("titulo", out.Titulo, "local", out.Local)
	return out, f.Err()
}

// SalvarPrazo cria (id zero) ou altera um prazo. Alterar reabre o que estava concluído.
func (s *Service) SalvarPrazo(ctx context.Context, id uuid.UUID, in PrazoEntrada) ([]Prazo, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return nil, err
	}
	p, err := conferirPrazo(in)
	if err != nil {
		return nil, err
	}
	agora := s.Now()
	acao := "prazo.alterar"
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if id == uuid.Nil {
			acao = "prazo.criar"
			_, err := tx.Exec(ctx, `INSERT INTO plataforma_prazos (id, tipo, titulo, local, observacao, vence_em, dia_base, repete, aviso_dias, criado_em, atualizado_em)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$10)`, uuid.Must(uuid.NewV7()), p.Tipo, p.Titulo, p.Local, p.Observacao, p.vence, p.vence.Day(), p.Repete, p.AvisoDias, agora)
			if err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE plataforma_prazos SET titulo=$3, local=$4, observacao=$5, vence_em=$6, dia_base=$7, repete=$8, aviso_dias=$9, atualizado_em=$10, concluido_em=NULL
				WHERE id=$1 AND tipo=$2`, id, p.Tipo, p.Titulo, p.Local, p.Observacao, p.vence, p.vence.Day(), p.Repete, p.AvisoDias, agora)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return apperr.NotFound("Registro")
			}
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: acao, AlvoTipo: p.Tipo, AlvoNome: p.Titulo, Motivo: p.Motivo, Dados: map[string]any{"vence_em": p.VenceEm, "repete": p.Repete}})
	})
	if err != nil {
		return nil, err
	}
	return s.Prazos(ctx, in.Tipo)
}

// proximaData avança `meses` e volta ao dia de origem quando o mês o tem (31/01 → 28/02 → 31/03).
func proximaData(atual time.Time, meses, diaBase int) time.Time {
	primeiro := time.Date(atual.Year(), atual.Month()+time.Month(meses), 1, 0, 0, 0, 0, time.UTC)
	ultimo := primeiro.AddDate(0, 1, -1).Day()
	return primeiro.AddDate(0, 0, min(diaBase, ultimo)-1)
}

// ConcluirPrazo marca como cumprido: o que se repete passa para a próxima data; o resto sai dos alertas.
func (s *Service) ConcluirPrazo(ctx context.Context, id uuid.UUID, in PrazoAcaoEntrada) ([]Prazo, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return nil, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return nil, err
	}
	agora := s.Now()
	var tipo string
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var titulo, repete string
		var vence time.Time
		var dia int
		var feito *time.Time
		err := tx.QueryRow(ctx, `SELECT tipo, titulo, repete, vence_em, dia_base, concluido_em FROM plataforma_prazos WHERE id = $1 FOR UPDATE`, id).
			Scan(&tipo, &titulo, &repete, &vence, &dia, &feito)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Registro")
		}
		if err != nil {
			return err
		}
		if feito != nil || (in.VenceEm != "" && in.VenceEm != vence.Format(br.LayoutData)) {
			return apperr.Conflict("Este registro já foi atualizado. Recarregue a tela e confira a data.")
		}
		nova := vence
		if m := mesesDaRepeticao[repete]; m > 0 {
			nova = proximaData(vence, m, dia)
			_, err = tx.Exec(ctx, `UPDATE plataforma_prazos SET vence_em = $2, atualizado_em = $3 WHERE id = $1`, id, nova, agora)
		} else {
			_, err = tx.Exec(ctx, `UPDATE plataforma_prazos SET concluido_em = $2, atualizado_em = $2 WHERE id = $1`, id, agora)
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "prazo.concluir", AlvoTipo: tipo, AlvoNome: titulo, Motivo: motivo, Dados: map[string]any{"vencia_em": vence.Format(br.LayoutData)}})
	})
	if err != nil {
		return nil, err
	}
	return s.Prazos(ctx, tipo)
}

func (s *Service) ExcluirPrazo(ctx context.Context, id uuid.UUID, in PrazoAcaoEntrada) error {
	d, err := s.Dono(ctx)
	if err != nil {
		return err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return err
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var tipo, titulo string
		err := tx.QueryRow(ctx, `DELETE FROM plataforma_prazos WHERE id = $1 RETURNING tipo, titulo`, id).Scan(&tipo, &titulo)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Registro")
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "prazo.excluir", AlvoTipo: tipo, AlvoNome: titulo, Motivo: motivo})
	})
}

// semNumeros troca os dígitos do id por letras: chaveAlerta apaga números, e cada prazo precisa da própria chave de alerta.
var semNumeros = strings.NewReplacer("0", "g", "1", "h", "2", "i", "3", "j", "4", "k", "5", "l", "6", "m", "7", "n", "8", "o", "9", "p")

// alertasDePrazos são os lembretes: o que venceu (crítico) e o que está dentro do aviso (atenção). Falha de leitura não derruba os
// demais alertas: vai para o log.
func (s *Service) alertasDePrazos(ctx context.Context) []Alerta {
	var ps []Prazo
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { ps, e = s.lerPrazos(ctx, tx, ""); return }); err != nil {
		slog.ErrorContext(ctx, "console: prazos dos alertas", "err", err)
		return nil
	}
	var out []Alerta
	for _, p := range ps {
		nome, area := "Obrigação", areaObrigacoes
		if p.Tipo == prazoChave {
			nome, area = "Chave", areaChaves
		}
		data := br.DataBR(p.VenceEm)
		a := Alerta{Area: area, Chave: "prazo:" + semNumeros.Replace(p.ID.String())}
		switch p.Situacao {
		case "vencido":
			a.Nivel, a.Titulo, a.Detalhe = "critico", nome+" com prazo vencido: "+p.Titulo, "Venceu em "+data+". Atualize a data no console."
		case "proximo":
			quando := "vence em " + texto.Plural(p.Dias, "dia", "dias")
			if p.Dias == 0 {
				quando = "vence hoje"
			}
			a.Nivel, a.Titulo, a.Detalhe = "atencao", nome+" "+quando+": "+p.Titulo, "Vencimento em "+data+"."
		default:
			continue
		}
		out = append(out, a)
	}
	return out
}
