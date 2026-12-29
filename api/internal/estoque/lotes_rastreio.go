package estoque

import (
	"bytes"
	"context"
	"fmt"
	"nitrous/api/internal/aprovacao"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/pdfkit"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
	pt "nitrous/api/internal/platform/texto"
)

// ---------- Rastreabilidade do lote (LOT-02, recall) ----------
// Responde «este lote veio de qual compra e foi para quem». Nada novo no banco: estoque_movimento_lotes liga o lote a cada movimento
// de estoque, e estoque_movimentos.origem/origem_id apontam o documento (compra, venda, devolução, transferência, perda, ajuste).

// RastroEvento é um movimento do lote, com o documento de onde veio.
type RastroEvento struct {
	Quando      time.Time  `json:"quando"`
	Sentido     string     `json:"sentido" enum:"tras,frente" doc:"tras: de onde o lote veio (compra, saldo inicial, ajuste de entrada); frente: para onde foi (venda, transferência, perda, devolução...)"`
	Tipo        string     `json:"tipo" doc:"compra, venda, devolucao, estorno_venda, transferencia_saida, transferencia_entrada, perda, ajuste_entrada, ajuste_saida, devolucao_compra, estorno_compra, saldo_inicial, outro"`
	Rotulo      string     `json:"rotulo"`
	Movimento   string     `json:"movimento" enum:"entrada,saida"`
	LojaID      uuid.UUID  `json:"loja_id"`
	LojaNome    string     `json:"loja_nome"`
	Quantidade  string     `json:"quantidade" doc:"Quanto deste lote o movimento levou ou trouxe"`
	DocumentoID *uuid.UUID `json:"documento_id,omitempty" doc:"Compra, pedido, transferência, ajuste ou devolução de origem"`
	Numero      *int64     `json:"numero" doc:"Número do documento"`
	Contraparte string     `json:"contraparte" doc:"Fornecedor, cliente («Consumidor» na venda sem cadastro) ou a outra loja da transferência"`
	ClienteID   *uuid.UUID `json:"cliente_id,omitempty"`
	NFeNumero   string     `json:"nfe_numero" doc:"Só nas compras"`
	NFeChave    string     `json:"nfe_chave" doc:"Só nas compras"`
	DataCompra  string     `json:"data_compra" doc:"Emissão da compra (AAAA-MM-DD), só nas compras"`
	CustoUnit   string     `json:"custo_unit" doc:"Vazio sem relatorios.custos.ver (S-08)" sensivel:"custo"`
	Valor       string     `json:"valor" doc:"Vazio sem relatorios.custos.ver (S-08)"`
}

// RastroCliente é uma venda do lote que ainda está com o cliente: a lista para o aviso de recall.
type RastroCliente struct {
	ClienteID  *uuid.UUID `json:"cliente_id,omitempty" doc:"Vazio na venda sem cadastro (consumidor)"`
	Nome       string     `json:"nome" doc:"«Consumidor» quando a venda não tem cliente cadastrado"`
	Telefone   string     `json:"telefone" doc:"Vazio sem cadastros.clientes.ver" sensivel:"contato"`
	Email      string     `json:"email" doc:"Vazio sem cadastros.clientes.ver" sensivel:"contato"`
	PedidoID   uuid.UUID  `json:"pedido_id"`
	Venda      int64      `json:"venda" doc:"Número da venda"`
	Data       string     `json:"data" doc:"AAAA-MM-DD"`
	LojaNome   string     `json:"loja_nome"`
	Comprou    string     `json:"comprou"`
	Devolveu   string     `json:"devolveu"`
	ComCliente string     `json:"com_cliente" doc:"Comprado menos o devolvido (devolução e estorno)"`
}

type RastroSaldo struct {
	LojaID   uuid.UUID `json:"loja_id"`
	LojaNome string    `json:"loja_nome"`
	Saldo    string    `json:"saldo"`
}

type RastroResumo struct {
	Recebido   string `json:"recebido" doc:"Entrou por compra, saldo inicial ou ajuste"`
	Vendido    string `json:"vendido"`
	Devolvido  string `json:"devolvido" doc:"Voltou de clientes (devolução ou estorno de venda)"`
	Perdido    string `json:"perdido" doc:"Baixado como perda"`
	SaldoAtual string `json:"saldo_atual" doc:"Nas lojas que o usuário acessa"`
	Clientes   int    `json:"clientes" doc:"Quantidade de clientes distintos que ainda têm o lote em posse (cada venda sem cadastro conta como um consumidor)"`
}

type RastroLote struct {
	ID         uuid.UUID       `json:"id"`
	ItemID     uuid.UUID       `json:"item_id"`
	ItemCodigo string          `json:"item_codigo"`
	ItemNome   string          `json:"item_nome"`
	FotoID     *uuid.UUID      `json:"foto_id,omitempty" doc:"Foto principal do produto"`
	Unidade    string          `json:"unidade"`
	Codigo     string          `json:"codigo"`
	Fabricacao string          `json:"fabricacao"`
	Validade   string          `json:"validade"`
	Resumo     RastroResumo    `json:"resumo"`
	Saldos     []RastroSaldo   `json:"saldos"`
	Eventos    []RastroEvento  `json:"eventos" doc:"Do mais antigo ao mais novo"`
	Clientes   []RastroCliente `json:"clientes"`
}

// tipoRastro traduz a origem do movimento (e se entrou ou saiu) para o tipo, o rótulo e o sentido do rastreio.
func tipoRastro(origem, mov string) (tipo, rotulo, sentido string) {
	switch origem {
	case "compra":
		return "compra", "Compra", "tras"
	case "migracao":
		return "saldo_inicial", "Saldo inicial", "tras"
	case "venda":
		return "venda", "Venda", "frente"
	case "estorno_venda":
		return "estorno_venda", "Estorno de venda", "frente"
	case "devolucao":
		return "devolucao", "Devolução de cliente", "frente"
	case "perda":
		return "perda", "Perda", "frente"
	case "devolucao_compra":
		return "devolucao_compra", "Devolução ao fornecedor", "frente"
	case "estorno_compra":
		return "estorno_compra", "Estorno de compra", "frente"
	case "transferencia":
		if mov == "entrada" {
			return "transferencia_entrada", "Transferência (entrada)", "frente"
		}
		return "transferencia_saida", "Transferência (saída)", "frente"
	case "ajuste", "contagem":
		if mov == "entrada" {
			return "ajuste_entrada", "Ajuste de entrada", "tras"
		}
		return "ajuste_saida", "Ajuste de saída", "frente"
	}
	if mov == "entrada" {
		return "outro", "Entrada", "tras"
	}
	return "outro", "Saída", "frente"
}

// RastrearLote devolve a história do lote: de onde veio (compras, NF-e, fornecedor), para onde foi (vendas, transferências, perdas,
// devoluções), o saldo por loja e a lista de clientes que ainda estão com a mercadoria. Respeita as lojas do usuário (S-04) e esconde o
// custo sem relatorios.custos.ver (S-08).
func (s *Service) RastrearLote(ctx context.Context, id uuid.UUID) (RastroLote, error) {
	if err := perms.Require(ctx, permLotesVer); err != nil {
		return RastroLote{}, err
	}
	out := RastroLote{ID: id, Saldos: []RastroSaldo{}, Eventos: []RastroEvento{}, Clientes: []RastroCliente{}}
	custos, contato := perms.PodeVerCustos(ctx), perms.Has(ctx, "cadastros.clientes.ver")
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var fab, val *time.Time
		err := tx.QueryRow(ctx, `SELECT l.item_id, i.codigo, i.nome, coalesce(u.sigla, ''), l.codigo, l.fabricacao, l.validade, `+anexo.FotoItem("i.id", "i.pai_id")+`
			FROM item_lotes l JOIN itens i ON i.id = l.item_id LEFT JOIN unidades u ON u.id = i.unidade_id WHERE l.id = $1`, id).
			Scan(&out.ItemID, &out.ItemCodigo, &out.ItemNome, &out.Unidade, &out.Codigo, &fab, &val, &out.FotoID)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Lote")
		}
		if err != nil {
			return err
		}
		out.Fabricacao, out.Validade = dstr(fab), dstr(val)
		if err := exigirLojaDoLote(ctx, tx, id, out.ItemID); err != nil {
			return err
		}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		var filtroLoja []uuid.UUID
		if restrito {
			filtroLoja = lojas
		}

		// saldo atual por loja
		rows, err := tx.Query(ctx, `SELECT lo.id, lo.nome, ll.atual FROM item_lote_lojas ll JOIN lojas lo ON lo.id = ll.loja_id
			WHERE ll.lote_id = $1 AND ll.atual > 0 AND ($2::uuid[] IS NULL OR ll.loja_id = ANY($2)) ORDER BY lo.nome`, id, filtroLoja)
		if err != nil {
			return err
		}
		saldoTotal := decimal.Zero
		for rows.Next() {
			var x RastroSaldo
			var q decimal.Decimal
			if err := rows.Scan(&x.LojaID, &x.LojaNome, &q); err != nil {
				rows.Close()
				return err
			}
			x.Saldo = q.String()
			saldoTotal = saldoTotal.Add(q)
			out.Saldos = append(out.Saldos, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		// movimentos do lote, do mais antigo ao mais novo
		rows, err = tx.Query(ctx, `SELECT m.created_at, m.tipo, m.origem, m.origem_id, m.origem_numero, coalesce(m.entidade, ''), ml.quantidade, m.custo_unit, lo.id, lo.nome
			FROM estoque_movimento_lotes ml JOIN estoque_movimentos m ON m.id = ml.movimento_id JOIN lojas lo ON lo.id = m.loja_id
			WHERE ml.lote_id = $1 AND ($2::uuid[] IS NULL OR m.loja_id = ANY($2)) ORDER BY m.created_at, m.id`, id, filtroLoja)
		if err != nil {
			return err
		}
		origens := make([]string, 0)
		var comprasIDs, pedidosIDs, devolIDs []uuid.UUID
		for rows.Next() {
			var e RastroEvento
			var origem string
			var q, custo decimal.Decimal
			if err := rows.Scan(&e.Quando, &e.Movimento, &origem, &e.DocumentoID, &e.Numero, &e.Contraparte, &q, &custo, &e.LojaID, &e.LojaNome); err != nil {
				rows.Close()
				return err
			}
			e.Tipo, e.Rotulo, e.Sentido = tipoRastro(origem, e.Movimento)
			e.Quantidade = q.String()
			if custos {
				e.CustoUnit, e.Valor = custo.StringFixed(2), q.Mul(custo).StringFixed(2)
			}
			if e.DocumentoID != nil {
				switch origem {
				case "compra", "estorno_compra":
					comprasIDs = append(comprasIDs, *e.DocumentoID)
				case "venda", "estorno_venda":
					pedidosIDs = append(pedidosIDs, *e.DocumentoID)
				case "devolucao":
					devolIDs = append(devolIDs, *e.DocumentoID)
				}
			}
			origens = append(origens, origem)
			out.Eventos = append(out.Eventos, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		// compras: fornecedor, NF-e e emissão
		type docCompra struct{ forn, nfe, chave, data string }
		compras := map[uuid.UUID]docCompra{}
		if len(comprasIDs) > 0 {
			rows, err = tx.Query(ctx, `SELECT c.id, f.nome, coalesce(c.nfe_numero, ''), coalesce(c.nfe_chave, ''), c.data_emissao
				FROM compras c JOIN pessoas f ON f.id = c.fornecedor_id WHERE c.id = ANY($1)`, comprasIDs)
			if err != nil {
				return err
			}
			for rows.Next() {
				var cid uuid.UUID
				var d docCompra
				var em time.Time
				if err := rows.Scan(&cid, &d.forn, &d.nfe, &d.chave, &em); err != nil {
					rows.Close()
					return err
				}
				d.data = em.Format("2006-01-02")
				compras[cid] = d
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}

		// devoluções de cliente apontam para a venda
		devolPedido := map[uuid.UUID]uuid.UUID{}
		if len(devolIDs) > 0 {
			rows, err = tx.Query(ctx, `SELECT id, pedido_id FROM devolucoes WHERE id = ANY($1)`, devolIDs)
			if err != nil {
				return err
			}
			for rows.Next() {
				var d, p uuid.UUID
				if err := rows.Scan(&d, &p); err != nil {
					rows.Close()
					return err
				}
				devolPedido[d] = p
				pedidosIDs = append(pedidosIDs, p)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}

		// quanto cada venda levou e devolveu, sem filtro de loja (movimento.LiquidoLotePorPedidoSQL: a mesma conta do público de Marketing)
		type liquido struct{ comprou, devolveu decimal.Decimal }
		porPedido := map[uuid.UUID]liquido{}
		ordemPedidos := []uuid.UUID{}
		rows, err = tx.Query(ctx, movimento.LiquidoLotePorPedidoSQL("$1"), id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var pid uuid.UUID
			var l liquido
			if err := rows.Scan(&pid, &l.comprou, &l.devolveu); err != nil {
				rows.Close()
				return err
			}
			porPedido[pid] = l
			ordemPedidos = append(ordemPedidos, pid)
			pedidosIDs = append(pedidosIDs, pid)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		// vendas: cliente (ou consumidor), número, data e loja
		type docVenda struct {
			numero           int64
			data, loja       string
			lojaID           uuid.UUID
			cliente          *uuid.UUID
			nome, tel, email string
		}
		vendas := map[uuid.UUID]docVenda{}
		if len(pedidosIDs) > 0 {
			rows, err = tx.Query(ctx, `SELECT p.id, coalesce(p.numero_venda, 0), p.data_venda, lo.nome, lo.id, p.cliente_id, coalesce(c.nome, ''),
					`+br.SQLCelularOuTelefone("c.celular", "c.telefone")+`, coalesce(c.email, '')
				FROM pedidos p JOIN lojas lo ON lo.id = p.loja_id LEFT JOIN pessoas c ON c.id = p.cliente_id WHERE p.id = ANY($1)`, pedidosIDs)
			if err != nil {
				return err
			}
			for rows.Next() {
				var pid uuid.UUID
				var d docVenda
				var dia *time.Time
				if err := rows.Scan(&pid, &d.numero, &dia, &d.loja, &d.lojaID, &d.cliente, &d.nome, &d.tel, &d.email); err != nil {
					rows.Close()
					return err
				}
				d.data = dstr(dia)
				if d.cliente == nil || d.nome == "" {
					d.nome = "Consumidor"
				}
				vendas[pid] = d
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
		}

		// completa os eventos e soma o resumo e os clientes
		var recebido, vendido, devolvido, perdido decimal.Decimal
		for i := range out.Eventos {
			e := &out.Eventos[i]
			q, _ := decimal.NewFromString(e.Quantidade)
			if e.Sentido == "tras" && e.Movimento == "entrada" {
				recebido = recebido.Add(q)
			}
			var pedido uuid.UUID
			switch origens[i] {
			case "compra", "estorno_compra":
				if e.DocumentoID != nil {
					if d, ok := compras[*e.DocumentoID]; ok {
						e.Contraparte, e.NFeNumero, e.NFeChave, e.DataCompra = d.forn, d.nfe, d.chave, d.data
					}
				}
			case "venda", "estorno_venda":
				if e.DocumentoID != nil {
					pedido = *e.DocumentoID
				}
			case "devolucao":
				if e.DocumentoID != nil {
					pedido = devolPedido[*e.DocumentoID]
				}
			}
			if pedido != uuid.Nil {
				if d, ok := vendas[pedido]; ok {
					e.Contraparte, e.ClienteID = d.nome, d.cliente
				}
				if origens[i] == "venda" {
					vendido = vendido.Add(q)
				} else {
					devolvido = devolvido.Add(q)
				}
			}
			if origens[i] == "perda" {
				perdido = perdido.Add(q)
			}
		}
		sort.SliceStable(ordemPedidos, func(i, j int) bool {
			a, b := vendas[ordemPedidos[i]], vendas[ordemPedidos[j]]
			if a.data != b.data {
				return a.data < b.data
			}
			return a.numero < b.numero
		})
		distintos, consumidores := map[uuid.UUID]bool{}, 0
		for _, pid := range ordemPedidos {
			a, d := porPedido[pid], vendas[pid]
			com := a.comprou.Sub(a.devolveu)
			if !com.IsPositive() {
				continue // devolveu tudo: não está mais com o cliente
			}
			if restrito && !slices.Contains(lojas, d.lojaID) {
				continue // só se mostra o que é de loja a que o usuário tem acesso (S-04)
			}
			c := RastroCliente{ClienteID: d.cliente, Nome: d.nome, PedidoID: pid, Venda: d.numero, Data: d.data, LojaNome: d.loja,
				Comprou: a.comprou.String(), Devolveu: a.devolveu.String(), ComCliente: com.String()}
			if contato {
				c.Telefone, c.Email = d.tel, d.email
			}
			if d.cliente != nil {
				distintos[*d.cliente] = true
			} else {
				consumidores++
			}
			out.Clientes = append(out.Clientes, c)
		}
		out.Resumo = RastroResumo{Recebido: recebido.String(), Vendido: vendido.String(), Devolvido: devolvido.String(), Perdido: perdido.String(),
			SaldoAtual: saldoTotal.String(), Clientes: len(distintos) + consumidores}
		return nil
	})
	return out, err
}

// AcharLote resolve «produto + código do lote» para o id do lote (o código vale sem diferença entre maiúsculas e minúsculas).
func (s *Service) AcharLote(ctx context.Context, produto, codigo string) (uuid.UUID, error) {
	if err := perms.Require(ctx, permLotesVer); err != nil {
		return uuid.Nil, err
	}
	itemID, err := uuid.Parse(produto)
	if err != nil {
		return uuid.Nil, apperr.Invalid(map[string]string{"item_id": "Produto inválido."})
	}
	var id uuid.UUID
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id FROM item_lotes WHERE item_id = $1 AND codigo = $2`, itemID, movimento.NormalizarCodigo(codigo)).Scan(&id)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Lote")
		}
		return err
	})
	return id, err
}

// ExportarRastroClientes gera a lista de clientes afetados (CSV «;», XLSX ou PDF). Só gera arquivo: avisar o cliente é outra ação.
func (s *Service) ExportarRastroClientes(ctx context.Context, id uuid.UUID, formato string, ps aprovacao.PedidoSaida) ([]byte, string, error) {
	if formato != "csv" && formato != "xlsx" && formato != "pdf" {
		return nil, "", apperr.Invalid(map[string]string{"formato": "Use csv, xlsx ou pdf."})
	}
	r, err := s.RastrearLote(ctx, id)
	if err != nil {
		return nil, "", err
	}
	r = acesso.Moldar(ctx, r) // PERM-17: o arquivo leva o mesmo que a tela mostra
	nome := "recall-lote-" + strings.ToLower(strings.Trim(slugRastro.Replace(r.Codigo), "-")) + "-" + br.Hoje()
	header := []string{"Cliente", "Telefone", "E-mail", "Venda", "Data", "Loja", "Comprado", "Devolvido", "Em posse do cliente"}
	linhas := make([][]string, 0, len(r.Clientes))
	for _, c := range r.Clientes {
		linhas = append(linhas, []string{c.Nome, c.Telefone, c.Email, fmt.Sprint(c.Venda), c.Data, c.LojaNome, c.Comprou, c.Devolveu, c.ComCliente})
	}
	// guarda único de exportação (PERM-18): a lista de clientes do recall também passa por motivo, limite e aprovação
	origem, err := aprovacao.NewService(s.db).ProtegerSaida(ctx, aprovacao.Saida{Modulo: "relatorios", Titulo: "Recall do lote " + r.Codigo, Cabecalho: header, Linhas: linhas, Motivo: ps.Motivo, Pedir: ps.Pedir})
	if err != nil || ps.Pedir {
		return nil, "", err
	}
	if formato == "pdf" {
		b, err := rastroPDF(r, time.Now(), origem)
		return b, nome + ".pdf", err
	}
	if formato == "csv" {
		b, err := planilha.ToCSV(header, linhas)
		return b, nome + ".csv", err
	}
	b, err := planilha.XLSXComOrigem("Clientes afetados", header, linhas, origem)
	return b, nome + ".xlsx", err
}

var slugRastro = strings.NewReplacer(" ", "-", "/", "-", "\\", "-", ":", "-", "*", "-", "?", "-", "\"", "-", "<", "-", ">", "-", "|", "-")

// subtituloRastro: «Produto (P01) · gerado em 01/12/2026 15:04 · 1 venda ainda com o cliente», «… 3 vendas …» (UX-67).
func subtituloRastro(r RastroLote, geradoEm time.Time) string {
	return fmt.Sprintf("%s (%s) · gerado em %s · %s em posse dos clientes", r.ItemNome, r.ItemCodigo, br.DataHoraBREm(geradoEm), pt.Plural(len(r.Clientes), "venda", "vendas"))
}

func rastroPDF(r RastroLote, geradoEm time.Time, origem string) ([]byte, error) {
	p := pdfkit.Nova("L", 15, true)
	p.SetCreationDate(pdfkit.DataFixa) // PDF reprodutível
	if origem != "" {                  // PERM-18b: quem, empresa e quando, no rodapé e na marca d'água
		p.SetFooterFunc(p.ComMarcaDagua(origem, p.Rodape(-9, [3]int{110, 118, 130}, pdfkit.CelulaRodape{Alinhamento: "L", Texto: func(int) string { return origem }})))
	}
	p.AddPage()
	p.SetFont("Helvetica", "B", 15)
	p.CellFormat(0, 8, p.Cod("Clientes com o lote "+r.Codigo), "", 1, "L", false, 0, "")
	p.SetFont("Helvetica", "", 10)
	p.CellFormat(0, 5, p.Cod(subtituloRastro(r, geradoEm)), "", 1, "L", false, 0, "")
	p.Ln(3)
	larg := []float64{55, 28, 52, 14, 20, 32, 17, 17, 32} // «Em posse do cliente» precisa de 32 mm
	cols := []string{"Cliente", "Telefone", "E-mail", "Venda", "Data", "Loja", "Comprado", "Devolvido", "Em posse do cliente"}
	cab := func() {
		p.SetFillColor(238, 238, 240)
		p.SetFont("Helvetica", "B", 8.5)
		for i, c := range cols {
			p.CellFormat(larg[i], 7, p.Cod(c), "B", 0, "L", true, 0, "")
		}
		p.Ln(7)
	}
	cab()
	p.SetFont("Helvetica", "", 8.5)
	for _, c := range r.Clientes {
		if p.GetY() > 185 {
			p.AddPage()
			cab()
			p.SetFont("Helvetica", "", 8.5)
		}
		data := c.Data
		if len(data) == 10 {
			data = data[8:] + "/" + data[5:7] + "/" + data[:4]
		}
		for i, v := range []string{pt.Reticencias(c.Nome, 34), c.Telefone, pt.Reticencias(c.Email, 32), fmt.Sprint(c.Venda), data, pt.Reticencias(c.LojaNome, 20), c.Comprou, c.Devolveu, c.ComCliente} {
			p.CellFormat(larg[i], 6.5, p.Cod(v), "", 0, "L", false, 0, "")
		}
		p.Ln(6.5)
	}
	if len(r.Clientes) == 0 {
		p.CellFormat(0, 7, p.Cod("Nenhuma unidade vendida deste lote permanece com clientes."), "", 1, "L", false, 0, "")
	}
	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
