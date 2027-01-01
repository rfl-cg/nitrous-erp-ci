package agenda

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// AG-09b: a camada «Marketing» mostra as campanhas de e-mail agendadas (mk_campanhas.agendada_para) e os próximos passos da régua de
// cobrança (cobranca_passos: vencimento + dias do passo, nas lojas com a régua ligada e ainda sem envio). Somente leitura; cada
// parte é uma consulta por intervalo. A régua mostra valores de contas a receber e por isso também exige financeiro.receber.ver.
type provedorMarketing struct{}

func (provedorMarketing) Camada() InfoCamada {
	return InfoCamada{CamadaMarketing, "Marketing", "marketing.promocoes.ver"}
}

func (provedorMarketing) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	out, err := campanhasAgendadas(ctx, tx, f)
	if err != nil {
		return nil, err
	}
	if !perms.Has(ctx, "financeiro.receber.ver") {
		return out, nil // os passos da régua mostram contas a receber (a dica da camada na tela diz isso)
	}
	regua, err := proximosPassosRegua(ctx, tx, f)
	if err != nil {
		return nil, err
	}
	out = append(out, regua...)
	return out, nil
}

func campanhasAgendadas(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	c := &consulta{}
	c.Raw("m.situacao = 'agendada'")
	c.intervalo("(m.agendada_para AT TIME ZONE 'America/Sao_Paulo')::date", f)
	if f.FiltrarLojas {
		c.Raw("(m.loja_id IS NULL OR m.loja_id = ANY(" + c.Param(f.Lojas) + "))")
	}
	rows, err := tx.Query(ctx, `SELECT m.id, m.nome, m.agendada_para, m.loja_id FROM mk_campanhas m
		WHERE `+c.where()+` ORDER BY m.agendada_para LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgendaItem
	for rows.Next() {
		var id uuid.UUID
		var nome string
		var quando time.Time
		var loja *uuid.UUID
		if err := rows.Scan(&id, &nome, &quando, &loja); err != nil {
			return nil, err
		}
		out = append(out, AgendaItem{ID: "campanha:" + id.String(), Tipo: "campanha_agendada", Inicio: quando, Dia: br.DataEm(quando), LojaID: loja,
			Titulo: "Campanha agendada: " + nome, Subtitulo: "Envio às " + quando.In(br.Fuso).Format("15:04"), Link: "/marketing/campanhas"})
	}
	return out, rows.Err()
}

func proximosPassosRegua(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	// A régua só dispara de hoje em diante: o passado não é projetado.
	de := f.De
	if hoje := br.Hoje(); de < hoje {
		de = hoje
	}
	if de > f.Ate {
		return nil, nil
	}
	passos, err := eventos.ProjetarCobranca(ctx, tx, de, f.Ate, f.Lojas, f.FiltrarLojas)
	if err != nil {
		return nil, err
	}
	var out []AgendaItem
	for _, p := range passos {
		dia, _ := meiaNoite(p.Dia)
		ini, d := diaTodo(dia)
		out = append(out, AgendaItem{ID: fmt.Sprintf("regua:%s:%d", d, p.Passo), Tipo: "regua_cobranca", Inicio: ini, DiaTodo: true, Dia: d, Quantidade: p.Quant,
			Titulo: tituloRegua(p.Quant), Subtitulo: "Passo " + quandoPassoRegua(p.Passo), Link: "/configuracoes/cobranca"})
	}
	return out, nil
}

// tituloRegua: «Régua de cobrança: 1 lembrete», «Régua de cobrança: 3 lembretes».
func tituloRegua(lembretes int) string {
	return "Régua de cobrança: " + texto.Plural(lembretes, "lembrete", "lembretes")
}

// quandoPassoRegua: «no dia do vencimento», «1 dia antes do vencimento», «3 dias depois do vencimento».
func quandoPassoRegua(passo int) string {
	switch {
	case passo == 0:
		return "no dia do vencimento"
	case passo < 0:
		return texto.Plural(-passo, "dia", "dias") + " antes do vencimento"
	}
	return texto.Plural(passo, "dia", "dias") + " depois do vencimento"
}
