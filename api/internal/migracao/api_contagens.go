package migracao

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	pt "nitrous/api/internal/platform/texto"
)

// Quanto há de cada recurso no GestãoClick (gestaoclick-63): a tela mostra antes de a pessoa marcar o que migrar. Só leitura.

// TotalRecursoGC é quantos registros o GestãoClick tem de um recurso, nas lojas ligadas.
type TotalRecursoGC struct {
	Recurso string `json:"recurso"`
	Total   int    `json:"total" doc:"Produtos das duas lojas contam uma vez; fotos contam as imagens; contas, as em aberto (de qualquer idade)"`
	Parcial bool   `json:"parcial" doc:"Alguma loja ou o recurso não está liberado para os tokens"`
	// EditadosAqui só vem no pedido «so_editados»
	EditadosAqui int `json:"editados_aqui,omitempty" required:"false" doc:"Já migrados e alterados ou excluídos no Nitrous depois: é o que «sobrescrever» substitui"`
}

// TotaisGC é a resposta das contagens.
type TotaisGC struct {
	Totais []TotalRecursoGC `json:"totais"`
}

// ContarGC conta os recursos pedidos (vazio = todos). Os de cadastro e contas custam poucas requisições; o histórico custa mais.
func (s *Service) ContarGC(ctx context.Context, recursos []string) (TotaisGC, error) {
	out := TotaisGC{Totais: []TotalRecursoGC{}}
	if err := s.exigirGC(ctx); err != nil {
		return out, err
	}
	var con ConexaoGC
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		con, err = lerConexao(ctx, tx)
		return err
	}); err != nil {
		return out, err
	}
	if !con.Configurada || con.TesteOK == nil || !*con.TesteOK {
		return out, apperr.InvalidMsg("Teste a conexão com o GestãoClick antes de contar.")
	}
	if f := (apperr.Fields{}); !pt.CabeLista(f, "recursos", len(recursos), pt.MaxOpcoes, "A lista de recursos") {
		return out, f.Err()
	}
	mapa := limparMapa(con.MapaLojas)
	if len(recursos) == 0 {
		for _, d := range catalogoGC {
			recursos = append(recursos, d.Chave)
		}
	}
	for i, c := range recursos {
		recursos[i] = strings.TrimSpace(c)
		if _, ok := defDe(recursos[i]); !ok {
			return out, apperr.Invalid(map[string]string{"recursos": "Recurso desconhecido: " + recursos[i] + "."})
		}
	}
	cli, err := s.cliente(ctx, 0)
	if err != nil {
		return out, err
	}
	var opcoes OpcoesGC
	for _, d := range recursosEmOrdem(recursos) {
		t := TotalRecursoGC{Recurso: d.Chave}
		if d.PorLoja && len(mapa) == 0 {
			t.Parcial = true // sem loja ligada não há o que contar por loja
			out.Totais = append(out.Totais, t)
			continue
		}
		us := d.unidades(opcoes, mapa, time.Now())
		var err error
		switch {
		case d.semTx:
			t.Total, err = contarFotos(ctx, cli, d, us)
		case d.lojaALoja:
			t.Total, t.Parcial, err = contarDistintos(ctx, cli, d, opcoes, mapa)
		default:
			for _, u := range us {
				n, sem, e := totalGC(ctx, cli, d, u)
				if e != nil {
					err = e
					break
				}
				t.Total, t.Parcial = t.Total+n, t.Parcial || sem
			}
		}
		if err != nil {
			return out, apperr.Conflict(mensagemGC(err))
		}
		out.Totais = append(out.Totais, t)
	}
	return out, nil
}

// ContarEditadosGC diz quantos registros já migrados foram alterados ou excluídos no Nitrous, por recurso, sem consultar o
// GestãoClick. Só entram os recursos que a pessoa edita aqui (e que «sobrescrever» substituiria).
func (s *Service) ContarEditadosGC(ctx context.Context, recursos []string) (TotaisGC, error) {
	out := TotaisGC{Totais: []TotalRecursoGC{}}
	if err := s.exigirGC(ctx); err != nil {
		return out, err
	}
	if f := (apperr.Fields{}); !pt.CabeLista(f, "recursos", len(recursos), pt.MaxOpcoes, "A lista de recursos") {
		return out, f.Err()
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, d := range recursosEmOrdem(recursos) {
			if !editaveis[d.Chave] {
				continue
			}
			t := TotalRecursoGC{Recurso: d.Chave}
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT g.nitrous_id, max(g.marca) AS marca FROM migracao_gc_ids g
					WHERE g.nitrous_id IN (SELECT nitrous_id FROM migracao_gc_ids WHERE recurso = $1) GROUP BY 1) m
				CROSS JOIN LATERAL (`+strings.Replace(sqlEstado, "$1::uuid", "m.nitrous_id", 1)+`) e
				WHERE m.marca IS NOT NULL AND (e.excluido OR e.em IS NULL OR e.em > m.marca)`, d.Chave).Scan(&t.EditadosAqui); err != nil {
				return err
			}
			out.Totais = append(out.Totais, t)
		}
		return nil
	})
	return out, err
}
