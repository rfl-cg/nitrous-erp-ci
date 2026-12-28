package canais

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/pdfkit"
	"nitrous/api/internal/platform/perms"
	pt "nitrous/api/internal/platform/texto"
)

// Lista de separação (CV-10): os itens dos pedidos escolhidos, somados por produto e por loja (onde o estoque está), mais os
// pacotes um a um para conferir na hora de embalar. O produto vem do vínculo do anúncio; o que ainda não tem vínculo aparece pelo
// SKU ou título do anúncio, marcado, para o vendedor não ficar de fora. O item ainda não tem campo de localização (prateleira):
// o «local» da lista é a loja. docs/modulos/canais-venda.md §3.9; decisão em PENDENCIAS.md.

// ItemSeparacao é uma linha da lista: o produto, em qual loja e quanto separar.
type ItemSeparacao struct {
	ItemID       *uuid.UUID `json:"item_id" doc:"Produto do Nitrous; vazio quando o anúncio ainda não tem vínculo"`
	FotoID       *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto (GET /campo/foto/{id})"`
	Codigo       string     `json:"codigo" doc:"Código do produto (ou o SKU do anúncio quando não há vínculo)"`
	CodigoBarras string     `json:"codigo_barras,omitempty"`
	Nome         string     `json:"nome"`
	Loja         string     `json:"loja" doc:"Loja de onde sai o produto (o local do estoque)"`
	Qtd          int        `json:"qtd" doc:"Unidades a separar"`
	Pacotes      int        `json:"pacotes" doc:"Em quantos pedidos o produto aparece"`
	Vinculado    bool       `json:"vinculado"`
	Localizacao  string     `json:"localizacao,omitempty" required:"false" doc:"Localização no estoque (somente com a opção ativada)"`
}

// LinhaPacote é um item dentro de um pacote da lista.
type LinhaPacote struct {
	Codigo string `json:"codigo"`
	Nome   string `json:"nome"`
	Qtd    int    `json:"qtd"`
}

// PacoteSeparacao é um pedido do canal (ou o carrinho com vários pedidos) com o que vai nele.
type PacoteSeparacao struct {
	PedidoID    uuid.UUID     `json:"pedido_id"`
	Canal       string        `json:"canal"`
	Conta       string        `json:"conta"`
	Loja        string        `json:"loja"`
	ExtPedidoID string        `json:"ext_pedido_id"`
	ExtPackID   string        `json:"ext_pack_id,omitempty"`
	Comprador   string        `json:"comprador"`
	Itens       []LinhaPacote `json:"itens"`
}

type ListaSeparacao struct {
	GeradaEm      time.Time         `json:"gerada_em"`
	Itens         []ItemSeparacao   `json:"itens"`
	Pacotes       []PacoteSeparacao `json:"pacotes"`
	TotalUnidades int               `json:"total_unidades"`
	SemVinculo    int               `json:"sem_vinculo" doc:"Linhas cujo anúncio ainda não está vinculado a um produto"`
}

type SeparacaoIn struct {
	PedidoIDs []uuid.UUID `json:"pedido_ids" minItems:"1" maxItems:"200" doc:"Pedidos do canal (id de listar pedidos para etiquetar)"`
}

// ListaDeSeparacao monta a lista dos pedidos informados.
func (s *Service) ListaDeSeparacao(ctx context.Context, in SeparacaoIn) (ListaSeparacao, error) {
	if err := perms.Require(ctx, PermPedidosVer); err != nil {
		return ListaSeparacao{}, err
	}
	ids := slices.Compact(slices.SortedFunc(slices.Values(in.PedidoIDs), func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) }))
	if len(ids) == 0 {
		return ListaSeparacao{}, apperr.Invalid(map[string]string{"pedido_ids": "Selecione ao menos um pedido."})
	}
	if len(ids) > maxPedidosEtiqueta {
		return ListaSeparacao{}, apperr.Invalid(map[string]string{"pedido_ids": fmt.Sprintf("Até %d pedidos por vez.", maxPedidosEtiqueta)})
	}
	out := ListaSeparacao{GeradaEm: s.agora(), Itens: []ItemSeparacao{}, Pacotes: []PacoteSeparacao{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		type chave struct {
			item  uuid.UUID
			loja  string
			livre string // sem vínculo: anúncio e variação
		}
		linhas := map[chave]*ItemSeparacao{}
		vistos := map[chave]map[uuid.UUID]bool{}
		var ordem []chave
		var chavesPacote [][]chave // por pacote, a chave de cada linha (para trocar pelo nome atual do produto)
		var todosItens []uuid.UUID
		for _, id := range ids {
			var pk PacoteSeparacao
			var loja uuid.UUID
			var cancelado *time.Time
			var raw []byte
			err := tx.QueryRow(ctx, `SELECT m.id, c.canal, c.apelido, c.loja_id, lj.nome, m.ext_pedido_id, m.ext_pack_id, m.comprador_apelido, m.cancelado_em, m.itens
				FROM mkt_pedidos m JOIN mkt_contas c ON c.id = m.conta_id JOIN lojas lj ON lj.id = c.loja_id WHERE m.id = $1`, id).Scan(&pk.PedidoID, &pk.Canal, &pk.Conta, &loja, &pk.Loja, &pk.ExtPedidoID, &pk.ExtPackID, &pk.Comprador, &cancelado, &raw)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Pedido do canal")
			}
			if err != nil {
				return err
			}
			if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
			if cancelado != nil {
				continue // pedido cancelado não se separa
			}
			var itens []ItemDoPedidoCanal
			// ROB-72: lista não cai por um pedido: itens ilegíveis vão para o Sentry e o pacote sai sem itens.
			if err := db.DecodificarJSON(raw, &itens, "mkt_pedidos.itens"); err != nil {
				observ.Falha(ctx, "canais.separacao_itens", err)
				itens = nil
			}
			pk.Itens = []LinhaPacote{}
			var kp []chave
			for _, i := range itens {
				k := chave{loja: pk.Loja}
				cod := i.SKU
				if i.ItemID != nil {
					k.item = *i.ItemID
					todosItens = append(todosItens, *i.ItemID)
				} else {
					k.livre = i.AnuncioExtID + "/" + i.VariacaoExtID
					if cod == "" {
						cod = i.AnuncioExtID
					}
				}
				l, ok := linhas[k]
				if !ok {
					l = &ItemSeparacao{ItemID: i.ItemID, Codigo: cod, Nome: i.Titulo, Loja: pk.Loja, Vinculado: i.ItemID != nil}
					if i.ItemNome != "" {
						l.Nome = i.ItemNome
					}
					linhas[k] = l
					vistos[k] = map[uuid.UUID]bool{}
					ordem = append(ordem, k)
				}
				l.Qtd += i.Qtd
				if !vistos[k][pk.PedidoID] {
					vistos[k][pk.PedidoID] = true
					l.Pacotes++
				}
				out.TotalUnidades += i.Qtd
				nome := l.Nome
				pk.Itens = append(pk.Itens, LinhaPacote{Codigo: cod, Nome: nome, Qtd: i.Qtd})
				kp = append(kp, k)
			}
			out.Pacotes = append(out.Pacotes, pk)
			chavesPacote = append(chavesPacote, kp)
		}
		// código, código de barras e nome atual dos produtos vinculados
		info := map[uuid.UUID][4]string{}
		fotos := map[uuid.UUID]*uuid.UUID{}
		if len(todosItens) > 0 {
			rows, err := tx.Query(ctx, `SELECT id, codigo, coalesce(codigo_barras, ''), nome, app_localizacao_estoque(id), `+anexo.FotoItem("itens.id", "itens.pai_id")+` FROM itens WHERE id = ANY($1)`, todosItens)
			if err != nil {
				return err
			}
			for rows.Next() {
				var id uuid.UUID
				var v [4]string
				var foto *uuid.UUID
				if err := rows.Scan(&id, &v[0], &v[1], &v[2], &v[3], &foto); err != nil {
					rows.Close()
					return err
				}
				info[id], fotos[id] = v, foto
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}
		for _, k := range ordem {
			l := linhas[k]
			if l.ItemID != nil {
				if v, ok := info[*l.ItemID]; ok {
					l.Codigo, l.CodigoBarras, l.Nome, l.Localizacao, l.FotoID = v[0], v[1], v[2], v[3], fotos[*l.ItemID]
				}
			} else {
				out.SemVinculo++
			}
			out.Itens = append(out.Itens, *l)
		}
		// os pacotes usam o código e o nome atuais do produto
		for pi, kp := range chavesPacote {
			for ii, k := range kp {
				out.Pacotes[pi].Itens[ii].Codigo, out.Pacotes[pi].Itens[ii].Nome = linhas[k].Codigo, linhas[k].Nome
			}
		}
		return nil
	})
	if err != nil {
		return ListaSeparacao{}, err
	}
	slices.SortFunc(out.Itens, func(a, b ItemSeparacao) int {
		if c := strings.Compare(a.Loja, b.Loja); c != 0 {
			return c
		}
		if c := strings.Compare(strings.ToLower(a.Nome), strings.ToLower(b.Nome)); c != 0 {
			return c
		}
		return strings.Compare(a.Codigo, b.Codigo)
	})
	return out, nil
}

// ArquivoSeparacao é o PDF da lista.
type ArquivoSeparacao struct {
	Nome  string
	Dados []byte
}

// SeparacaoPDF gera a lista em PDF (A4) para imprimir: primeiro os produtos (com caixa para marcar), depois os pacotes.
func (s *Service) SeparacaoPDF(ctx context.Context, in SeparacaoIn) (ArquivoSeparacao, error) {
	l, err := s.ListaDeSeparacao(ctx, in)
	if err != nil {
		return ArquivoSeparacao{}, err
	}
	b, err := separacaoPDF(l)
	if err != nil {
		return ArquivoSeparacao{}, err
	}
	return ArquivoSeparacao{Nome: "separacao-" + l.GeradaEm.In(brasilia).Format("20060102-150405") + ".pdf", Dados: b}, nil
}

func separacaoPDF(l ListaSeparacao) ([]byte, error) {
	p := pdfkit.Nova("P", 12, true)
	p.SetAutoPageBreak(true, 14)
	p.SetCreationDate(l.GeradaEm)
	rodape := p.Rodape(-10, [3]int{110, 110, 120},
		pdfkit.CelulaRodape{Alinhamento: "C", Texto: func(n int) string { return fmt.Sprintf("Lista de separação · página %d", n) }})
	p.SetFooterFunc(func() {
		rodape()
		p.SetTextColor(0, 0, 0)
	})
	p.AddPage()
	texto := func(estilo string, tam, w, alt float64, s, alinha string, borda string, fundo bool) {
		p.SetFont("Helvetica", estilo, tam)
		p.CellFormat(w, alt, p.Cod(pt.Reticencias(s, int(w*2.3))), borda, 0, alinha, fundo, 0, "")
	}
	p.SetFont("Helvetica", "B", 16)
	p.CellFormat(0, 8, p.Cod("Lista de separação"), "", 1, "L", false, 0, "")
	p.SetFont("Helvetica", "", 9)
	p.CellFormat(0, 5, p.Cod(textoGeradaSeparacao(l)), "", 1, "L", false, 0, "")
	if l.SemVinculo > 0 {
		p.SetTextColor(160, 90, 0)
		p.CellFormat(0, 5, p.Cod(textoSemVinculoSeparacao(l.SemVinculo)), "", 1, "L", false, 0, "")
		p.SetTextColor(0, 0, 0)
	}
	p.Ln(3)

	larg := []float64{8, 28, 92, 26, 16, 16}
	cab := func() {
		p.SetFillColor(238, 238, 240)
		for i, c := range []string{"", "Código", "Produto", "Cód. barras", "Qtd", "Pedidos"} {
			al := "L"
			if i >= 4 {
				al = "R"
			}
			texto("B", 8.5, larg[i], 6.5, c, al, "", true)
		}
		p.Ln(6.5)
	}
	lojaAtual := "\x00"
	for _, i := range l.Itens {
		if i.Loja != lojaAtual {
			lojaAtual = i.Loja
			p.Ln(2)
			p.SetFont("Helvetica", "B", 11)
			p.CellFormat(0, 7, p.Cod("Local: "+i.Loja), "", 1, "L", false, 0, "")
			cab()
		}
		if p.GetY() > 270 {
			p.AddPage()
			cab()
		}
		y := p.GetY()
		p.Rect(13.5, y+1.2, 4, 4, "D")
		p.SetX(12 + larg[0])
		nome := i.Nome
		if i.Localizacao != "" { // a prateleira vai na frente: o nome é cortado no fim
			nome = "[" + i.Localizacao + "] " + nome
		}
		if !i.Vinculado {
			nome = "* " + nome
		}
		texto("", 9, larg[1], 6.5, i.Codigo, "L", "B", false)
		texto("", 9, larg[2], 6.5, nome, "L", "B", false)
		texto("", 9, larg[3], 6.5, i.CodigoBarras, "L", "B", false)
		texto("B", 10, larg[4], 6.5, fmt.Sprint(i.Qtd), "R", "B", false)
		texto("", 9, larg[5], 6.5, fmt.Sprint(i.Pacotes), "R", "B", false)
		p.Ln(6.5)
	}

	p.AddPage()
	p.SetFont("Helvetica", "B", 13)
	p.CellFormat(0, 8, p.Cod("Pacotes"), "", 1, "L", false, 0, "")
	for _, pk := range l.Pacotes {
		if p.GetY() > 255 {
			p.AddPage()
		}
		p.SetFillColor(238, 238, 240)
		titulo := fmt.Sprintf("%s · pedido %s", nomeCanalPT(pk.Canal), pk.ExtPedidoID)
		if pk.ExtPackID != "" {
			titulo += " · pacote " + pk.ExtPackID
		}
		texto("B", 9.5, 120, 6.5, titulo, "L", "", true)
		texto("", 9, 66, 6.5, pk.Comprador+" · "+pk.Loja, "R", "", true)
		p.Ln(6.5)
		for _, it := range pk.Itens {
			y := p.GetY()
			if y > 275 {
				p.AddPage()
				y = p.GetY()
			}
			p.Rect(13.5, y+1.2, 3.6, 3.6, "D")
			p.SetX(20)
			texto("", 9, 26, 6, it.Codigo, "L", "", false)
			texto("", 9, 120, 6, it.Nome, "L", "", false)
			texto("B", 9.5, 20, 6, fmt.Sprintf("%d un", it.Qtd), "R", "", false)
			p.Ln(6)
		}
		p.Ln(2)
	}
	var out bytes.Buffer
	if err := p.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func nomeCanalPT(canal string) string { return nomeDoCanal(canal) }

// textoGeradaSeparacao: a linha de cima da lista, «Gerada em … · 1 pacote · 1 unidade».
func textoGeradaSeparacao(l ListaSeparacao) string {
	return fmt.Sprintf("Gerada em %s · %s · %s", br.DataHoraBREm(l.GeradaEm), pt.Plural(len(l.Pacotes), "pacote", "pacotes"), pt.Plural(l.TotalUnidades, "unidade", "unidades"))
}

// textoSemVinculoSeparacao: o aviso das linhas sem produto ligado ao anúncio.
func textoSemVinculoSeparacao(n int) string {
	return pt.Plural(n, "linha sem produto vinculado", "linhas sem produto vinculado") + " ao anúncio (marcadas com *): confira o produto pelo título."
}
