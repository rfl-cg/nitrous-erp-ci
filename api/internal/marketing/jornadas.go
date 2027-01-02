package marketing

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

// CRM-G13: jornadas por gatilho sobre o motor de promoções por e-mail (MK). A jornada é só a regra (quando, para quem, qual modelo); quem
// manda é a fila do MK (RodarFila), com o consentimento, os bloqueios, a janela das 8h às 20h, a cota e o «envio real desligado» de sempre.
// A regra de cada gatilho e a rotina diária estão em jornadas_gatilho.go e jornadas_rotina.go.

type SalvarJornadaMarketing struct {
	Nome             string    `json:"nome" minLength:"1" maxLength:"100" jsonschema:"nome da jornada (até 100 caracteres)"`
	Gatilho          string    `json:"gatilho" enum:"aniversario,pos_venda,reativacao" jsonschema:"momento de disparo da jornada. aniversario: no dia do aniversário do cliente (clientes nascidos em 29/02 recebem em 28/02 nos anos que não são bissextos); pos_venda: N dias depois de uma venda; reativacao: quando o cliente completa N dias sem comprar"`
	Dias             int       `json:"dias,omitempty" minimum:"0" maximum:"3650" jsonschema:"pos_venda: dias depois da venda (1 a 3650); reativacao: dias sem comprar (1 a 3650); aniversario: deixe em branco ou 0"`
	CampanhaModeloID uuid.UUID `json:"campanha_modelo_id" jsonschema:"id (uuid) da promoção por e-mail usada como modelo: assunto, remetente e conteúdo são copiados para cada envio (o público dela é ignorado). Precisa ter loja, assunto e conteúdo"`
	SilencioDias     int       `json:"silencio_dias" minimum:"0" maximum:"365" default:"7" jsonschema:"intervalo mínimo em dias por cliente: quem recebeu qualquer jornada nesse prazo não recebe outra (0 desativa). Padrão 7"`
	Versao           int       `json:"versao,omitempty" jsonschema:"versão lida no GET da jornada; reenviada para não sobrescrever alterações de outro usuário"`
}

type JornadaMarketing struct {
	ID uuid.UUID `json:"id"`
	SalvarJornadaMarketing
	CampanhaModeloNome string                `json:"campanha_modelo_nome"`
	Ativa              bool                  `json:"ativa"`
	AtivadaEm          *time.Time            `json:"ativada_em,omitempty"`
	UltimaRodadaEm     *time.Time            `json:"ultima_rodada_em,omitempty"`
	UltimoErro         string                `json:"ultimo_erro,omitempty" jsonschema:"o motivo da falha na última preparação de envio, se houver"`
	Disparos           int                   `json:"disparos" jsonschema:"clientes que já entraram na jornada (um por ocorrência)"`
	Totais             TotaisEnviosMarketing `json:"totais" jsonschema:"o funil dos e-mails da jornada: público, enviados, entregues, abertos, cliques e descadastros"`
	CriadoEm           time.Time             `json:"criado_em"`
}

const colunasJornada = `j.id,j.nome,j.gatilho,j.dias,j.campanha_modelo_id,j.silencio_dias,j.versao,coalesce(m.nome,''),j.ativa,j.ativada_em,
	j.ultima_rodada_em,j.ultimo_erro,j.criado_em`

const baseJornada = ` FROM mk_jornadas j JOIN mk_campanhas m ON m.id=j.campanha_modelo_id`

func lerJornada(row pgx.Row) (j JornadaMarketing, err error) {
	err = row.Scan(&j.ID, &j.Nome, &j.Gatilho, &j.Dias, &j.CampanhaModeloID, &j.SilencioDias, &j.Versao, &j.CampanhaModeloNome, &j.Ativa,
		&j.AtivadaEm, &j.UltimaRodadaEm, &j.UltimoErro, &j.CriadoEm)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperr.NotFound("Jornada")
	}
	return
}

func jornadaPorID(ctx context.Context, tx pgx.Tx, id uuid.UUID, trava bool) (JornadaMarketing, error) {
	q := "SELECT " + colunasJornada + baseJornada + " WHERE j.id=$1"
	if trava {
		q += " FOR UPDATE OF j"
	}
	return lerJornada(tx.QueryRow(ctx, q, id))
}

func validarJornada(in *SalvarJornadaMarketing) error {
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" || utf8.RuneCountInString(in.Nome) > 100 || strings.ContainsAny(in.Nome, "\r\n") {
		return apperr.Invalid(map[string]string{"nome": "Informe um nome de até 100 caracteres, sem quebras de linha."})
	}
	switch in.Gatilho {
	case gatilhoAniversario:
		if in.Dias != 0 {
			return apperr.Invalid(map[string]string{"dias": "O envio de aniversário ocorre no próprio dia: deixe os dias em branco."})
		}
	case gatilhoPosVenda, gatilhoReativacao:
		if in.Dias < 1 || in.Dias > 3650 {
			return apperr.Invalid(map[string]string{"dias": "Informe de 1 a 3650 dias."})
		}
	default:
		return apperr.Invalid(map[string]string{"gatilho": "Escolha aniversário, pós-venda ou reativação."})
	}
	if in.SilencioDias < 0 || in.SilencioDias > 365 {
		return apperr.Invalid(map[string]string{"silencio_dias": "Informe de 0 a 365 dias."})
	}
	if in.CampanhaModeloID == uuid.Nil {
		return apperr.Invalid(map[string]string{"campanha_modelo_id": "Escolha a promoção que serve de modelo."})
	}
	return nil
}

// conferirModelo vê que o modelo é da empresa (RLS), da loja do usuário e está pronto para sair: é a mesma regra de agendar uma promoção.
func conferirModelo(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	m, err := campanhaPorID(ctx, tx, id)
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			return apperr.NotFound("Promoção modelo")
		}
		return err
	}
	if m.LojaID != nil {
		if err := perms.RequireLoja(ctx, tx, *m.LojaID); err != nil {
			return err
		}
	}
	return conferirConteudo(m)
}

func (s *Service) SalvarJornada(ctx context.Context, id uuid.UUID, in SalvarJornadaMarketing) (out JornadaMarketing, err error) {
	if err = perms.Require(ctx, editarPublico); err != nil {
		return
	}
	if err = validarJornada(&in); err != nil {
		return
	}
	p := authctx.Atual(ctx)
	var autor *uuid.UUID
	if p.UserID != uuid.Nil {
		autor = &p.UserID
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := conferirModelo(ctx, tx, in.CampanhaModeloID); err != nil {
			return err
		}
		if id == uuid.Nil {
			var novo uuid.UUID
			if err := tx.QueryRow(ctx, `INSERT INTO mk_jornadas (nome,gatilho,dias,campanha_modelo_id,silencio_dias,criado_por)
				VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, in.Nome, in.Gatilho, in.Dias, in.CampanhaModeloID, in.SilencioDias, autor).Scan(&novo); err != nil {
				return err
			}
			id = novo
			if err := audit.Log(ctx, tx, "mk_jornada", id, "criada", nil); err != nil {
				return err
			}
		} else {
			// A ativação (permissão de enviar e, no MCP, a aprovação de uma pessoa) vale para a regra que foi ligada: quem só edita não pode
			// trocar gatilho, dias, modelo ou silêncio de uma jornada ativa (mudaria quem recebe o quê sem passar pela ativação). O nome pode.
			atual, err := jornadaPorID(ctx, tx, id, true)
			if err != nil {
				return err
			}
			if atual.Ativa && (atual.Gatilho != in.Gatilho || atual.Dias != in.Dias || atual.CampanhaModeloID != in.CampanhaModeloID || atual.SilencioDias != in.SilencioDias) {
				return apperr.Conflict("A jornada está ativa. Desative-a antes de alterar o gatilho, os dias, o modelo ou o silêncio; com ela ativa, apenas o nome pode ser alterado.")
			}
			// Mudar a regra faz a rotina olhar de novo hoje (ultimo_dia volta a nulo); o registro de quem já entrou continua valendo.
			tag, err := tx.Exec(ctx, `UPDATE mk_jornadas SET nome=$1,gatilho=$2,dias=$3,campanha_modelo_id=$4,silencio_dias=$5,ultimo_dia=NULL,
				ultimo_erro='',versao=versao+1 WHERE id=$6 AND versao=$7`, in.Nome, in.Gatilho, in.Dias, in.CampanhaModeloID, in.SilencioDias, id, in.Versao)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				if _, err := jornadaPorID(ctx, tx, id, false); err != nil {
					return err
				}
				return apperr.Conflict("A jornada foi alterada. Atualize a página.")
			}
			if err := audit.Log(ctx, tx, "mk_jornada", id, "alterada", nil); err != nil {
				return err
			}
		}
		out, err = jornadaPorID(ctx, tx, id, false)
		return err
	})
	return
}

func (s *Service) Jornada(ctx context.Context, id uuid.UUID) (out JornadaMarketing, err error) {
	if err = perms.Require(ctx, verPublico+"|"+enviarPromocao); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		out, err = jornadaPorID(ctx, tx, id, false)
		if err != nil {
			return err
		}
		unica := []JornadaMarketing{out}
		if err := totaisDasJornadas(ctx, tx, unica); err != nil {
			return err
		}
		out = unica[0]
		return nil
	})
	return
}

type FiltrosJornadasMarketing struct {
	httpapi.ListParams
	Gatilho string `query:"gatilho" enum:"aniversario,pos_venda,reativacao" doc:"apenas as jornadas deste gatilho"`
	Ativa   string `query:"ativa" enum:"sim,nao" doc:"sim: apenas as ativas; nao: apenas as desativadas"`
}

func (s *Service) Jornadas(ctx context.Context, f FiltrosJornadasMarketing) (out httpapi.Page[JornadaMarketing], err error) {
	if err = perms.Require(ctx, verPublico+"|"+enviarPromocao); err != nil {
		return
	}
	campos := apperr.Fields{}
	db.OpcaoFiltro(campos, "ativa", f.Ativa, "sim", "nao")
	if err = campos.Err(); err != nil {
		return
	}
	jan := paginaJanela(f.ListParams)
	out.Page, out.PerPage = jan.Page, jan.Per
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		const filtro = baseJornada + ` WHERE ($1='' OR j.gatilho=$1) AND ($2='' OR j.ativa=($2='sim')) AND ($3='' OR strpos(lower(j.nome),lower($3))>0)`
		args := []any{f.Gatilho, f.Ativa, f.Q}
		if err := tx.QueryRow(ctx, "SELECT count(*)"+filtro, args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(len(args) + 1)
		rows, err := tx.Query(ctx, "SELECT "+colunasJornada+filtro+" ORDER BY j.ativa DESC,lower(j.nome) "+db.DirecaoDe(f.Order)+",j.id"+limite, append(args, argsJ...)...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (JornadaMarketing, error) { return lerJornada(row) })
		if err != nil {
			return err
		}
		return totaisDasJornadas(ctx, tx, out.Items)
	})
	return
}

// totaisDasJornadas junta, por jornada, o funil das promoções filhas (os mesmos totais de uma promoção do MK) e quantos clientes já entraram.
func totaisDasJornadas(ctx context.Context, tx pgx.Tx, js []JornadaMarketing) error {
	if len(js) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(js))
	for i, j := range js {
		ids[i] = j.ID
	}
	rows, err := tx.Query(ctx, `SELECT c.jornada_id,`+totaisMarketingSQL+` FROM mk_envios m JOIN mk_campanhas c ON c.id=m.campanha_id
		WHERE c.jornada_id=ANY($1) GROUP BY c.jornada_id`, ids)
	if err != nil {
		return err
	}
	totais := make(map[uuid.UUID]TotaisEnviosMarketing, len(ids))
	for rows.Next() {
		var id uuid.UUID
		var t TotaisEnviosMarketing
		if err := rows.Scan(&id, &t.Publico, &t.Enviados, &t.Entregues, &t.Abertos, &t.Cliques, &t.Descadastros); err != nil {
			rows.Close()
			return err
		}
		totais[id] = t
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT jornada_id,count(*) FROM mk_jornada_disparos WHERE jornada_id=ANY($1) GROUP BY jornada_id`, ids)
	if err != nil {
		return err
	}
	disparos := make(map[uuid.UUID]int, len(ids))
	for rows.Next() {
		var id uuid.UUID
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return err
		}
		disparos[id] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range js {
		js[i].Totais, js[i].Disparos = totais[js[i].ID], disparos[js[i].ID]
	}
	return nil
}

// AtivarJornada liga a rotina para esta jornada. É o passo que faz sair e-mail de verdade, então exige a permissão de enviar promoções (no MCP,
// ainda a aprovação de uma pessoa) e o envio da plataforma disponível: com o envio real desligado, a jornada não liga.
func (s *Service) AtivarJornada(ctx context.Context, id uuid.UUID) (out JornadaMarketing, err error) {
	if err = perms.Require(ctx, enviarPromocao); err != nil {
		return
	}
	if s.sender == nil || !s.sender.Ativo() {
		return out, apperr.Conflict("O envio de promoções da plataforma está indisponível.")
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		j, err := jornadaPorID(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if j.Ativa {
			out = j
			return nil
		}
		if err := conferirModelo(ctx, tx, j.CampanhaModeloID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mk_jornadas SET ativa=true,ativada_em=now(),ultimo_dia=NULL,ultimo_erro='',versao=versao+1 WHERE id=$1`, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "mk_jornada", id, "ativada", nil); err != nil {
			return err
		}
		out, err = jornadaPorID(ctx, tx, id, false)
		return err
	})
	return
}

// DesativarJornada para a rotina e cancela o que a jornada ainda tem na fila (as promoções filhas não aparecem na lista de promoções, então este
// é o único botão de parar). Quem já entrou continua registrado: religar a jornada não manda de novo a mesma ocorrência.
func (s *Service) DesativarJornada(ctx context.Context, id uuid.UUID) (out JornadaMarketing, err error) {
	if err = perms.Require(ctx, enviarPromocao); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		j, err := jornadaPorID(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if !j.Ativa {
			out = j
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE mk_jornadas SET ativa=false,versao=versao+1 WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mk_campanhas SET situacao='cancelada',concluida_em=now(),pausa_motivo='',versao=versao+1
			WHERE jornada_id=$1 AND situacao IN ('agendada','enviando','pausada')`, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "mk_jornada", id, "desativada", nil); err != nil {
			return err
		}
		out, err = jornadaPorID(ctx, tx, id, false)
		return err
	})
	return
}
