package conversa

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// CO-02: desfazer por passo. Cada ação confirmada vira uma linha de ia_passos com o jeito de desfazer pelo MESMO service do módulo
// (excluir o lançamento, estornar a baixa, lançar o ajuste ao contrário…). Quem desfaz precisa das mesmas permissões de quem fez, e o
// service recusa o que a regra do módulo não deixa (período fechado, baixa feita depois, etc.): a conversa não força nada.

type reverso struct {
	Acao       string           `json:"acao"` // excluir_lancamento, estornar_baixa, ajuste_inverso, transferencia_inversa, excluir_compra, excluir_cotacao, excluir_agenda
	Tipo       string           `json:"tipo,omitempty"`
	ID         string           `json:"id,omitempty"`
	BaixaID    string           `json:"baixa_id,omitempty"`
	Origem     string           `json:"origem,omitempty"`
	Destino    string           `json:"destino,omitempty"`
	Itens      []map[string]any `json:"itens,omitempty"`
	LojaID     string           `json:"loja_id,omitempty"` // loja onde o ajuste foi feito: o desfazer só vale nela
	Marca      string           `json:"marca,omitempty"`   // estado do registro logo depois da ação (passos_marca.go)
	EmTransito bool             `json:"-"`                 // lido na hora de desfazer
}

// permDesfazer é a permissão que o service do módulo exige para o reverso. Quem não a tem não vê o botão «Desfazer».
func permDesfazer(rv reverso) string {
	switch rv.Acao {
	case "excluir_lancamento":
		return "financeiro." + rv.Tipo + ".excluir"
	case "estornar_baixa":
		return "financeiro.baixar"
	case "ajuste_inverso":
		return "estoque.ajustes.criar"
	case "transferencia_inversa":
		return "estoque.transferencias.criar"
	case "excluir_compra":
		return "estoque.compras.excluir"
	case "excluir_cotacao":
		return "estoque.cotacoes.excluir"
	case "excluir_agenda":
		return agenda.PermEditar
	}
	return ""
}

func textoDe(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func itensDe(m map[string]any) []map[string]any {
	var out []map[string]any
	l, _ := m["itens"].([]any)
	for _, x := range l {
		if it, ok := x.(map[string]any); ok {
			out = append(out, map[string]any{"item_id": textoDe(it, "item_id"), "quantidade": textoDe(it, "quantidade")})
		}
	}
	return out
}

// registrarPasso grava o passo de uma ação que acabou de ser executada. Devolve uuid.Nil quando não há como desfazer.
//
// baixasAntes são as baixas do lançamento antes da confirmação (só para «baixar_lancamento»): o estorno desfaz a que apareceu depois.
//
// Limites conhecidos: desfazer uma entrada de estoque lança a saída na mesma quantidade, e o service recusa se o saldo já foi consumido;
// o custo médio NÃO volta ao valor de antes (a saída sai pelo custo médio atual).
func (s *Service) registrarPasso(ctx context.Context, pr authctx.Principal, a assistente.IAAcao, baixasAntes map[string]bool) (uuid.UUID, error) {
	var argsRaw, resRaw []byte
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT argumentos, coalesce(resultado, '{}'::jsonb) FROM ia_acoes WHERE id = $1`, a.ID).Scan(&argsRaw, &resRaw)
	}); err != nil {
		return uuid.Nil, err
	}
	var args, res map[string]any
	_ = json.Unmarshal(argsRaw, &args)
	_ = json.Unmarshal(resRaw, &res)
	id := textoDe(res, "id")
	rv := reverso{ID: id}
	switch a.Ferramenta {
	case "criar_lancamento":
		rv.Acao, rv.Tipo = "excluir_lancamento", textoDe(args, "tipo")
	case "baixar_lancamento":
		rv.Acao, rv.Tipo, rv.ID = "estornar_baixa", textoDe(args, "tipo"), textoDe(args, "id")
		u, err := uuid.Parse(rv.ID)
		if err != nil {
			return uuid.Nil, nil
		}
		l, err := s.fin.Obter(ctx, rv.Tipo, u)
		if err != nil {
			return uuid.Nil, nil
		}
		for i := len(l.Baixas) - 1; i >= 0; i-- { // a baixa mais recente que ainda vale
			if !l.Baixas[i].Estornada {
				rv.BaixaID = l.Baixas[i].ID.String()
				break
			}
		}
		if rv.BaixaID == "" {
			return uuid.Nil, nil
		}
	case "fazer_ajuste_estoque":
		rv.Acao, rv.Tipo, rv.Itens, rv.LojaID = "ajuste_inverso", map[string]string{"entrada": "saida", "saida": "entrada"}[textoDe(args, "tipo")], itensDe(args), pr.LojaID.String()
	case "transferir_estoque":
		rv.Acao, rv.Origem, rv.Destino, rv.Itens = "transferencia_inversa", textoDe(args, "loja_destino_id"), textoDe(args, "loja_origem_id"), itensDe(args)
	case "lancar_compra":
		rv.Acao = "excluir_compra"
	case "criar_cotacao":
		rv.Acao = "excluir_cotacao"
	case "criar_compromisso", "criar_lembrete", "criar_tarefa":
		rv.Acao = "excluir_agenda"
	default:
		return uuid.Nil, nil
	}
	if rv.ID == "" || (rv.Acao == "ajuste_inverso" && rv.Tipo == "") {
		return uuid.Nil, nil
	}
	if p := permDesfazer(rv); p != "" && !pr.Can(p) {
		return uuid.Nil, nil // sem a permissão do reverso, não há botão «Desfazer»
	}
	var passo uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if m, ok := marcados[rv.Acao]; ok {
			marca, err := marcaDe(ctx, tx, m, rv.ID)
			if err != nil {
				return err
			}
			rv.Marca = marca
		}
		rj, _ := json.Marshal(rv)
		novo := uuid.Must(uuid.NewV7())
		reg := uuid.Nil
		if u, err := uuid.Parse(textoDe(res, "id")); err == nil {
			reg = u
		}
		var regp any
		if reg != uuid.Nil {
			regp = reg
		}
		if err := tx.QueryRow(ctx, `INSERT INTO ia_passos (id, tenant_id, usuario_id, acao_id, modulo, ferramenta, titulo, registro_id, link, reverso)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (tenant_id, acao_id) DO UPDATE SET reverso = ia_passos.reverso RETURNING id`,
			novo, pr.UserID, a.ID, moduloDe(a.Ferramenta), a.Ferramenta, a.Cartao.Titulo, regp, linkDe(a), rj).Scan(&passo); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "ia_passo", passo, "registrado", map[string]any{"ferramenta": a.Ferramenta, "acao_id": a.ID})
	})
	return passo, err
}

func linkDe(a assistente.IAAcao) string {
	if a.Resultado != nil {
		return a.Resultado.Link
	}
	return ""
}

// desfazer desfaz um passo da pessoa pelo service do módulo. O passo é «reservado» antes (um só desfazer por vez) e volta a valer se o
// service recusar. As recusas da conversa (prazo, loja, cotação já enviada) saem dentro da mesma transação da reserva.
func (m *mod) desfazer(ctx context.Context, passo uuid.UUID) error {
	if err := perms.RequireHumano(perms.SemPlano(ctx), assistente.PermAgir, "Somente um usuário conectado pode desfazer um passo do Assistente."); err != nil {
		return err
	}
	var rv reverso
	var titulo string
	err := m.s.db.Tx(ctx, func(tx pgx.Tx) error {
		var raw []byte
		var estado string
		var fresco bool
		err := tx.QueryRow(ctx, `SELECT reverso, titulo, estado, created_at > now() - make_interval(secs => $3) FROM ia_passos WHERE id = $1 AND usuario_id = $2 FOR UPDATE`,
			passo, m.pr.UserID, janelaDesfazer.Seconds()).Scan(&raw, &titulo, &estado, &fresco)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Passo")
		}
		if err != nil {
			return err
		}
		if estado != "ativo" {
			return apperr.Conflict("Este passo já foi desfeito.")
		}
		if !fresco {
			return apperr.Conflict("O prazo de 2 h para desfazer passou.")
		}
		_ = json.Unmarshal(raw, &rv)
		if rv.Acao == "ajuste_inverso" && rv.LojaID != "" && rv.LojaID != m.pr.LojaID.String() {
			return apperr.Conflict("Este ajuste foi feito na loja " + nomeLoja(ctx, tx, rv.LojaID) + ". Troque para ela para desfazer.")
		}
		if rv.Acao == "transferencia_inversa" { // a que ainda não chegou se desfaz cancelando: não há o que retirar do destino
			var situacao string
			if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT situacao FROM transferencias WHERE id = $1`, rv.ID), &situacao); err != nil {
				return err
			}
			if situacao == "cancelada" { // o cancelamento já devolveu o estoque à origem: não há o que desfazer
				return apperr.Conflict("Esta transferência já foi cancelada pela tela de Transferências. Nada foi desfeito.")
			}
			rv.EmTransito = situacao == "em_transito"
		}
		if lojaSaida := map[string]string{"ajuste_inverso": rv.LojaID, "transferencia_inversa": rv.Origem}[rv.Acao]; lojaSaida != "" && !rv.EmTransito && (rv.Acao == "transferencia_inversa" || rv.Tipo == "saida") {
			// o reverso retira o que entrou: se o saldo já foi usado, não desfaz (o estoque não vai para o negativo por causa do «desfaz»)
			for _, it := range rv.Itens {
				var atual, precisa decimal.Decimal
				precisa = num.DecOuZero(textoDe(it, "quantidade"))
				if err := tx.QueryRow(ctx, `SELECT atual FROM item_lojas WHERE item_id = $1 AND loja_id = $2`, textoDe(it, "item_id"), lojaSaida).Scan(&atual); err != nil && err != pgx.ErrNoRows {
					return err
				}
				if atual.LessThan(precisa) {
					// o saldo também falta porque o registro mudou na tela (contagem, «zerar», recebimento com falta): aí é isso que se diz
					if err := conferenciaDe(passo, rv)(ctx, tx); err != nil {
						return err
					}
					return apperr.Conflict("O estoque que entrou já foi usado (saldo " + atual.String() + ", seria preciso retirar " + precisa.String() + "). Faça o ajuste pela tela de Estoque.")
				}
			}
		}
		if rv.Acao == "excluir_cotacao" {
			var sit string
			if err := tx.QueryRow(ctx, `SELECT `+estoque.SituacaoCotacaoSQL+` FROM cotacoes c WHERE c.id = $1 AND c.deleted_at IS NULL`, rv.ID).Scan(&sit); err != nil {
				if err == pgx.ErrNoRows {
					return apperr.Conflict("A cotação não existe mais.")
				}
				return err
			}
			if sit != "rascunho" {
				return apperr.Conflict("A cotação já foi enviada aos fornecedores (ou respondida). Desfaça pela tela de Cotações.")
			}
		}
		_, err = tx.Exec(ctx, `UPDATE ia_passos SET estado = 'desfeito', desfeito_em = now() WHERE id = $1`, passo)
		return err
	})
	if err != nil {
		if ap, ok := apperr.As(err); ok && ap.Kind == apperr.KindConflict {
			m.r.dizer(ap.Msg)
			return nil
		}
		return err
	}
	if err := m.s.executarReverso(ctx, rv, conferenciaDe(passo, rv)); err != nil {
		// a reversão falhou: o passo volta a valer, com contexto novo (o pedido pode ter sido cancelado)
		if e := m.s.db.Tx(context.WithoutCancel(ctx), func(tx pgx.Tx) error {
			_, e := tx.Exec(context.WithoutCancel(ctx), `UPDATE ia_passos SET estado = 'ativo', desfeito_em = NULL WHERE id = $1`, passo)
			return e
		}); e != nil {
			slog.ErrorContext(ctx, "conversa: não consegui devolver o passo a «ativo»", "passo", passo, "erro", e)
		}
		if ap, ok := apperr.As(err); ok {
			if ap.Kind == apperr.KindForbidden {
				m.r.dizer("Você não tem permissão para desfazer isto. Solicite a quem tem a permissão, ou faça a ação pela tela do módulo.")
			} else {
				m.r.dizer("Não foi possível desfazer: " + ap.Msg)
			}
			return nil
		}
		return err
	}
	_ = m.s.db.Tx(ctx, func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "ia_passo", passo, "desfeito", map[string]any{"acao": rv.Acao})
	})
	m.r.cartao(Cartao{Tipo: TipoSucesso, Titulo: "Desfeito", Texto: titulo + ": desfeito."})
	m.r.dizer("Desfeito: " + titulo + ".")
	return nil
}

func nomeLoja(ctx context.Context, tx pgx.Tx, id string) string {
	lid, err := uuid.Parse(id)
	if err != nil {
		return "de origem"
	}
	n, achou, err := db.NomeDe(ctx, tx, "lojas", lid)
	if err != nil || !achou { // sem loja (ou leitura falha): o texto padrão de sempre
		return "de origem"
	}
	return "«" + n + "»"
}

func (s *Service) executarReverso(ctx context.Context, rv reverso, conferir edicao.Conferencia) error {
	id, err := uuid.Parse(rv.ID)
	if err != nil {
		return apperr.InvalidMsg("Passo sem registro.")
	}
	switch rv.Acao {
	case "excluir_lancamento":
		_, err = s.fin.Excluir(ctx, rv.Tipo, []uuid.UUID{id}, conferir)
	case "estornar_baixa":
		b, e := uuid.Parse(rv.BaixaID)
		if e != nil {
			return apperr.InvalidMsg("Passo sem baixa.")
		}
		_, err = s.fin.EstornarBaixas(ctx, rv.Tipo, id, &b, conferir)
	case "ajuste_inverso":
		_, err = s.est.CriarAjuste(ctx, estoque.AjusteInput{Tipo: rv.Tipo, Observacoes: "Desfeito pela Conversa", Itens: itensQtd(rv.Itens)}, conferir)
	case "transferencia_inversa":
		if rv.EmTransito {
			_, err = s.est.CancelarTransferencia(ctx, id, conferir)
			break
		}
		o, e1 := uuid.Parse(rv.Origem)
		d, e2 := uuid.Parse(rv.Destino)
		if e1 != nil || e2 != nil {
			return apperr.InvalidMsg("Passo sem lojas.")
		}
		_, err = s.est.CriarTransferencia(ctx, estoque.TransferenciaInput{LojaOrigemID: o, LojaDestinoID: d, Observacoes: "Desfeito pela Conversa", Itens: itensQtd(rv.Itens)}, conferir)
	case "excluir_compra":
		_, err = s.est.ExcluirCompras(ctx, []uuid.UUID{id}, conferir)
	case "excluir_cotacao":
		_, err = s.est.ExcluirCotacoes(ctx, []uuid.UUID{id}, conferir)
	case "excluir_agenda":
		err = s.agd.Excluir(ctx, id, conferir)
	default:
		return apperr.InvalidMsg("Este passo não pode ser desfeito.")
	}
	return err
}

func itensQtd(l []map[string]any) []estoque.ItemQtdInput {
	out := make([]estoque.ItemQtdInput, 0, len(l))
	for _, it := range l {
		if id, err := uuid.Parse(textoDe(it, "item_id")); err == nil {
			out = append(out, estoque.ItemQtdInput{ItemID: id, Quantidade: textoDe(it, "quantidade")})
		}
	}
	return out
}
