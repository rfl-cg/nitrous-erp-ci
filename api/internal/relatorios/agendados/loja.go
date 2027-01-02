package agendados

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// A loja do envio agendado. Na tela, «Loja atual» é o filtro em branco e vale a loja da sessão; a rodada agendada não tem sessão. Por
// isso a loja é gravada ao salvar, resolvida na hora para os agendamentos antigos e conferida a cada envio: relatório sem loja
// resolvida nunca sai vazio como «ok».

// filtroDaOrigem diz como a origem trata o `loja_id` (o Painel cobre todas as lojas de cada pessoa). fixa: a loja da receita.
func (s *Service) filtroDaOrigem(ctx context.Context, origem, relatorioID string, personalizado *uuid.UUID) (aceita, atual bool, fixa string, err error) {
	switch {
	case origem == "relatorio":
		aceita, atual = s.rel.FiltroDeLoja(relatorioID)
	case origem == "personalizado" && personalizado != nil:
		return s.rel.FiltroDeLojaPersonalizado(ctx, *personalizado)
	}
	return aceita, atual, "", nil
}

// gravarLoja põe nos filtros a loja que «Loja atual» quer dizer para quem está salvando e confere a loja escolhida.
func (s *Service) gravarLoja(ctx context.Context, tx pgx.Tx, e *RelAgendamentoEntrada, anterior *linhaAg, f apperr.Fields) error {
	if len(f) > 0 { // origem inválida: não há o que gravar
		return nil
	}
	aceita, atual, fixa, err := s.filtroDaOrigem(ctx, e.Origem, e.RelatorioID, e.PersonalizadoID)
	if err != nil {
		return err
	}
	if !aceita { // a fonte não filtra loja (ou mudou): uma loja guardada faria toda rodada falhar
		delete(e.Filtros, "loja_id")
		return nil
	}
	if fixa != "" { // a receita já escolheu: o envio segue a receita
		delete(e.Filtros, "loja_id")
		return nil
	}
	v := strings.TrimSpace(e.Filtros["loja_id"])
	if v == "" && !atual {
		return nil
	}
	// a tela não mostra a loja do personalizado: mudar o horário não pode trocar a loja que o envio já usa
	if v == "" && e.Origem == "personalizado" && anterior != nil && anterior.PersonalizadoID != nil && *anterior.PersonalizadoID == *e.PersonalizadoID {
		if ja := anterior.Filtros["loja_id"]; ja == "todas" {
			v = ja
		} else if id, err := uuid.Parse(ja); err == nil {
			if _, ok, err := perms.LojaEmUso(ctx, tx, id); err != nil {
				return err
			} else if ok {
				v = ja
			}
		}
	}
	if v == "" {
		if id := authctx.Atual(ctx).LojaID; id != uuid.Nil {
			v = id.String()
		} else if padrao, ok, err := perms.LojaPadrao(ctx, tx); err != nil {
			return err
		} else if ok {
			v = padrao
		}
	}
	if v != "todas" {
		id, err := uuid.Parse(v)
		ok := false
		if err == nil {
			if _, ok, err = perms.LojaEmUso(ctx, tx, id); err != nil {
				return err
			}
		}
		if !ok {
			f.Add("filtros.loja_id", "Esta loja não está disponível (foi inativada ou você não tem acesso). Escolha outra loja.")
			return nil
		}
	}
	e.Filtros["loja_id"] = v
	return nil
}

// lojaDaRodada é o `loja_id` com que o envio roda, no contexto de quem agendou: o da receita, o gravado ou, num agendamento antigo
// em branco, o padrão da pessoa. Vazio = a origem não filtra loja. motivo: a loja não serve mais e o envio não pode sair.
func (s *Service) lojaDaRodada(ctx context.Context, ag linhaAg) (loja, motivo string, err error) {
	aceita, atual, v, err := s.filtroDaOrigem(ctx, ag.Origem, ag.RelatorioID, ag.PersonalizadoID)
	saida := "edite o envio para usar outra loja"
	if v != "" {
		saida = "altere a loja no relatório personalizado"
	}
	if _, sem := semAcesso(err); sem { // a geração da tabela trata a falta de acesso ao relatório, como sempre
		return "", "", nil
	}
	if err != nil || !aceita {
		return "", "", err
	}
	if v == "" {
		v = ag.Filtros["loja_id"]
	}
	if v == "" && !atual {
		return "todas", "", nil
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if v == "" {
			padrao, ok, err := perms.LojaPadrao(ctx, tx)
			if err != nil {
				return err
			}
			if !ok {
				motivo = "Quem agendou não tem acesso a nenhuma loja ativa. Restabeleça o acesso a uma loja e retome o envio."
				return nil
			}
			v = padrao
		}
		if v == "todas" {
			return nil
		}
		nome, ok := "", false
		if id, errID := uuid.Parse(v); errID == nil {
			var err error
			if nome, ok, err = perms.LojaEmUso(ctx, tx, id); err != nil {
				return err
			}
		}
		if !ok {
			if nome != "" {
				nome = " «" + nome + "»"
			}
			motivo = "A loja" + nome + " deste envio foi inativada ou quem agendou perdeu o acesso a ela. Reative a loja ou restabeleça o acesso e retome, ou " + saida + "."
		}
		return nil
	})
	return v, motivo, err
}

// rotuloLojas diz no e-mail de cada pessoa de quais lojas são as linhas que ela recebeu.
func (s *Service) rotuloLojas(ctx context.Context, loja string) (string, error) {
	if loja == "" {
		return "", nil
	}
	var nomes []string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ids []uuid.UUID
		if loja == "todas" {
			permitidas, restrito, err := perms.Restrito(ctx, tx)
			if err != nil || !restrito {
				return err
			}
			ids = permitidas
		} else {
			id, err := uuid.Parse(loja)
			if err != nil {
				return err
			}
			ids = []uuid.UUID{id}
		}
		rows, err := tx.Query(ctx, `SELECT nome FROM lojas WHERE id = ANY($1) ORDER BY nome`, ids)
		if err != nil {
			return err
		}
		nomes, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	switch {
	case err != nil:
		return "", err
	case len(nomes) == 0:
		return "Lojas: todas.", nil
	case len(nomes) == 1:
		return "Loja: " + nomes[0] + ".", nil
	}
	return "Lojas: " + strings.Join(nomes, ", ") + ".", nil
}
