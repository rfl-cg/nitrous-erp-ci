package agenda

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// CRM-G04: a camada «Cadências» mostra o passo que falta de cada inscrição ativa (ligar, mandar a mensagem, visitar, tarefa) no dia do passo.
// Uma consulta por intervalo em crm_cadencia_inscricoes (nada é copiado para a agenda, então a rotina repetida não duplica item); o dia
// que o vendedor deixa passar continua aparecendo no dia dele, marcado como atrasado, até ele fazer, pular ou a rotina pular. Somente
// leitura: fazer, pular, parar e confirmar o envio acontecem na aba «Cadências» do CRM de campo.
type provedorCadencias struct{}

func (provedorCadencias) Camada() InfoCamada {
	return InfoCamada{CamadaCadencias, "Cadências", "rotas.ver|rotas.visitar"}
}

type passoCadencia struct {
	inscricao uuid.UUID
	dia       time.Time
	cadencia  string
	tipo      string
	titulo    string
	contato   string
	ordem     int
	total     int
}

func (provedorCadencias) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	c := &consulta{}
	c.Raw("i.situacao = 'ativa'")
	c.intervalo("i.proximo_em", f)
	// Quem só tem «fazer a própria rota» (rotas.visitar) vê só os seus, mesmo na «Equipe».
	quem := []uuid.UUID{f.UserID}
	if f.Equipe {
		pred, err := acesso.Escopo(ctx, tx, acesso.DomVisitas, acesso.OpVer)
		if err != nil {
			return nil, err
		}
		if pred.Restrito() {
			quem = pessoasNoEscopo(f.Pessoas, pred, f.UserID)
		} else {
			quem = f.Pessoas
		}
	}
	if len(quem) > 0 {
		fs, err := funcionariosDe(ctx, tx, quem)
		if err != nil {
			return nil, err
		}
		c.Raw("i.vendedor_id = ANY(" + c.Param(fs) + ")")
	}
	rows, err := tx.Query(ctx, `SELECT i.id, i.proximo_em, k.nome, p.tipo, p.titulo, p.ordem,
			(SELECT count(*) FROM crm_cadencia_passos x WHERE x.cadencia_id = i.cadencia_id)::int,
			CASE WHEN o.id IS NOT NULL THEN `+nomeCliente("pe")+` || ' · ' || o.titulo ELSE coalesce(nullif(`+nomeCliente("pe")+`, ''), pr.nome, '') END
		FROM crm_cadencia_inscricoes i
		JOIN crm_cadencias k ON k.id = i.cadencia_id
		JOIN LATERAL (SELECT x.ordem, x.tipo, x.titulo FROM crm_cadencia_passos x WHERE x.cadencia_id = i.cadencia_id AND x.ordem >= i.passo_atual ORDER BY x.ordem LIMIT 1) p ON true
		LEFT JOIN pessoas pe ON pe.id = i.pessoa_id
		LEFT JOIN prospeccoes pr ON pr.id = i.prospeccao_id
		LEFT JOIN crm_oportunidades o ON o.id = i.oportunidade_id
		WHERE `+c.where()+` ORDER BY i.proximo_em, k.nome, i.id LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	porDia := map[string][]passoCadencia{}
	var dias []time.Time
	for rows.Next() {
		var x passoCadencia
		if err := rows.Scan(&x.inscricao, &x.dia, &x.cadencia, &x.tipo, &x.titulo, &x.ordem, &x.total, &x.contato); err != nil {
			return nil, err
		}
		k := x.dia.Format(time.DateOnly)
		if _, ja := porDia[k]; !ja {
			dias = append(dias, x.dia)
		}
		porDia[k] = append(porDia[k], x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	hoje := br.Hoje()
	var out []AgendaItem
	for _, dia := range dias {
		xs := porDia[dia.Format(time.DateOnly)]
		ini, d := diaTodo(dia)
		it := AgendaItem{Tipo: "cadencia_passo", Inicio: ini, DiaTodo: true, Dia: d, Quantidade: len(xs), Atrasado: d < hoje}
		if len(xs) == 1 {
			x := xs[0]
			it.ID = fmt.Sprintf("cadencia:%s:%d", x.inscricao, x.ordem)
			it.Titulo = tituloPassoCadencia(x.tipo, x.titulo)
			it.Subtitulo = fmt.Sprintf("%s · cadência «%s», passo %d de %d", x.contato, x.cadencia, x.ordem, x.total)
			it.Link = "/vendas/crm-campo?aba=cadencias&inscricao=" + x.inscricao.String()
		} else {
			it.ID = "cadencias:" + d
			it.Titulo = texto.Plural(len(xs), "passo de cadência", "passos de cadência")
			it.Subtitulo = "Ligar, mensagens e visitas combinados com os clientes"
			it.Link = "/vendas/crm-campo?aba=cadencias&dia=" + d
		}
		out = append(out, it)
	}
	return out, nil
}

// tituloPassoCadencia: «Ligar: apresentar a empresa», «Confirmar WhatsApp: oferta de boas-vindas», «Visitar: levar o catálogo».
func tituloPassoCadencia(tipo, titulo string) string {
	rotulo := map[string]string{"ligar": "Ligar", "mensagem": "Confirmar WhatsApp", "visita": "Visitar", "tarefa": "Fazer"}[tipo]
	if rotulo == "" {
		return titulo
	}
	return rotulo + ": " + titulo
}
