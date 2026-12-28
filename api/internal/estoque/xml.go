package estoque

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fiscal/nfexml"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ---------- Importar XML da NF-e de entrada ----------
// A leitura não grava nada: devolve a compra pré-preenchida para a tela conferir e salvar.

type ItemXML struct {
	NItemXML     int        `json:"n_item_xml,omitempty"`
	Codigo       string     `json:"codigo" doc:"Código do produto no fornecedor (cProd)"`
	EAN          string     `json:"ean"`
	Nome         string     `json:"nome"`
	NCM          string     `json:"ncm"`
	CEST         string     `json:"cest" doc:"YT-01: CEST da nota (vazio se não informa)"`
	Unidade      string     `json:"unidade"`
	Quantidade   string     `json:"quantidade"`
	CustoUnit    string     `json:"custo_unit" doc:"Já com frete, desconto, impostos e outras despesas conforme as configurações" sensivel:"custo"`
	ValorNota    string     `json:"valor_nota" doc:"vProd da nota" sensivel:"custo"`
	DescontoNota string     `json:"desconto_nota" doc:"COM-03: vDesc do item na nota (a conferência com o pedido compara vProd − vDesc)" sensivel:"custo"`
	ItemID       *uuid.UUID `json:"item_id" doc:"Produto do cadastro vinculado (vazio: não encontrado)"`
	ItemNome     string     `json:"item_nome"`
	FotoID       *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto vinculado (GET /campo/foto/{id})"`
	Lote         string     `json:"lote" doc:"OE-26: lote informado na nota (rastro/nLote); vazio se a nota não informa"`
	Validade     string     `json:"validade" doc:"OE-26: validade do lote (rastro/dVal), AAAA-MM-DD"`
	Fabricacao   string     `json:"fabricacao" doc:"OE-26: fabricação do lote (rastro/dFab), AAAA-MM-DD"`
	ControlaLote bool       `json:"controla_lote" doc:"OE-26: o produto vinculado controla lote e validade"`
	// OE-10: a linha da nota veio numa embalagem do produto (caixa, fardo). A quantidade e o custo continuam na unidade da nota
	// (a caixa); a compra converte pelo fator.
	EmbalagemID    *uuid.UUID `json:"embalagem_id" doc:"OE-10: embalagem do produto identificada pelo código ou pela unidade da nota; vazio: unidade base"`
	EmbalagemSigla string     `json:"embalagem_sigla"`
	EmbalagemFator string     `json:"embalagem_fator" doc:"OE-10: unidades base por embalagem (1 = sem embalagem)"`
}

type FornecedorXML struct {
	ID        *uuid.UUID                    `json:"id" doc:"Vazio: fornecedor não cadastrado"`
	Documento string                        `json:"documento" sensivel:"pessoal"`
	Nome      string                        `json:"nome"`
	Fantasia  string                        `json:"fantasia"`
	IE        string                        `json:"ie"`
	Compra    *cadastros.CompraDoFornecedor `json:"compra,omitempty" required:"false" doc:"COM-02: situação do fornecedor cadastrado para compras; bloqueado impede salvar a compra; em espera exige confirmação"`
}

type CompraXML struct {
	NFeNumero        string         `json:"nfe_numero"`
	NFeChave         string         `json:"nfe_chave"`
	DataEmissao      string         `json:"data_emissao"`
	Fornecedor       FornecedorXML  `json:"fornecedor"`
	TransportadoraID *uuid.UUID     `json:"transportadora_id"`
	Frete            string         `json:"frete" sensivel:"custo"`
	Total            string         `json:"total" sensivel:"custo"`
	Itens            []ItemXML      `json:"itens"`
	Parcelas         []ParcelaInput `json:"parcelas"`
	JaImportada      *int64         `json:"ja_importada" doc:"Número da compra que já usa esta chave"`

	VerificacaoXML *sefaz.VerificacaoXML `json:"verificacao_xml,omitempty" doc:"Resultado da verificação da assinatura do XML recebido"`
	ComprovanteXML string                `json:"comprovante_xml,omitempty" doc:"Resultado autenticado para informar ao salvar a compra"`

	Conferencia *ConferenciaNota `json:"conferencia,omitempty" required:"false" doc:"COM-03: conferência em três vias da nota com o pedido de compra aberto do fornecedor; só informa, nunca bloqueia"`
}

func somaTags(inner []byte, tags ...string) decimal.Decimal {
	total := decimal.Zero
	alvo := map[string]bool{}
	for _, t := range tags {
		alvo[t] = true
	}
	// O texto de cada elemento é lido inteiro: comentários e CDATA no meio do valor não o dividem em parcelas.
	sefaz.TextosXML(inner, func(nome, texto string) {
		if alvo[nome] {
			if v, err := decimal.NewFromString(texto); err == nil {
				total = total.Add(v)
			}
		}
	})
	return total
}

// lerNFeCompra lê o XML da entrada de compra: só aceita nfeProc ou NFe e exige o infNFe@Id; o resto é da nfexml.Ler.
func lerNFeCompra(conteudo []byte) (nfexml.NFe, error) {
	invalido := apperr.InvalidMsg("Este arquivo não é um XML de NF-e válido.")
	l, err := nfexml.Ler(conteudo)
	if err != nil || (l.Raiz != "nfeProc" && l.Raiz != "NFe") || l.NFe.InfNFe.ID == "" {
		return nfexml.NFe{}, invalido
	}
	// nItem não numérico era recusado quando o campo era int.
	for _, d := range l.NFe.InfNFe.Det {
		if _, err := nfexml.Int(d.NItem); err != nil {
			return nfexml.NFe{}, invalido
		}
	}
	return l.NFe, nil
}

// MaxXMLCompra é o teto do XML da NF-e do fornecedor. Fica no service (regra 1): a API lê até MaxXMLCompra+1
// (httpapi.LerUpload) e o MCP chama o mesmo LerXML, então o arquivo grande dá a mensagem do tamanho, não «XML inválido».
const MaxXMLCompra = 5 << 20

func (s *Service) LerXML(ctx context.Context, conteudo []byte) (CompraXML, error) {
	return s.LerXMLComPedido(ctx, conteudo, nil)
}

// LerXMLComPedido lê a nota e a confere com o pedido de compra (COM-03): o pedido aberto do fornecedor que mais combina, ou o
// escolhido em pedidoID. A conferência só informa; divergência nunca barra a leitura.
func (s *Service) LerXMLComPedido(ctx context.Context, conteudo []byte, pedidoID *uuid.UUID) (CompraXML, error) {
	if err := perms.Require(ctx, "estoque.compras.importar"); err != nil {
		return CompraXML{}, err
	}
	return s.lerEConferirXML(ctx, conteudo, pedidoID)
}

// lerEConferirXML pressupõe que o chamador já conferiu a permissão da operação.
func (s *Service) lerEConferirXML(ctx context.Context, conteudo []byte, pedidoID *uuid.UUID) (CompraXML, error) {
	out, err := s.lerXMLSemPermissao(ctx, conteudo)
	if err != nil {
		return out, err
	}
	out.Conferencia, err = s.conferenciaDaNota(ctx, out, pedidoID)
	return out, err
}

func (s *Service) lerXML(ctx context.Context, conteudo []byte) (CompraXML, error) {
	if err := perms.Require(ctx, "estoque.compras.importar"); err != nil {
		return CompraXML{}, err
	}
	return s.lerXMLSemPermissao(ctx, conteudo)
}

// lerXMLSemPermissao lê a nota sem conferir a permissão: quem chama confere a sua (importar para a tela de importação;
// só ver compras para a conferência de leitura, que não grava nada).
func (s *Service) lerXMLSemPermissao(ctx context.Context, conteudo []byte) (CompraXML, error) {
	if len(conteudo) > MaxXMLCompra {
		return CompraXML{}, apperr.InvalidMsg("O XML excede 5 MB.")
	}
	// Lê o mesmo elemento que a verificação da assinatura: raiz nfeProc -> sua NFe; raiz NFe -> ela mesma.
	n, err := lerNFeCompra(conteudo)
	if err != nil {
		return CompraXML{}, err
	}
	inf := n.InfNFe
	out := CompraXML{NFeNumero: inf.Ide.NNF, NFeChave: strings.TrimPrefix(inf.ID, "NFe"), Itens: []ItemXML{}, Parcelas: []ParcelaInput{}}
	emi := inf.Ide.DhEmi
	if emi == "" {
		emi = inf.Ide.DEmi
	}
	if len(emi) >= 10 {
		out.DataEmissao = emi[:10]
	} else {
		out.DataEmissao = br.Hoje()
	}
	doc := br.Doc(inf.Emit.CNPJ + inf.Emit.CPF)
	out.VerificacaoXML = sefaz.VerificarNFeRecebida(conteudo)
	p := authctx.Atual(ctx)
	dados, _ := json.Marshal(comprovanteCompraXML{Verificacao: out.VerificacaoXML, XML: conteudo})
	if cifrado, err := s.cofre.Cifrar(dados, contextoComprovanteXML(p.TenantID, p.LojaID, out.NFeChave, doc)); err == nil {
		out.ComprovanteXML = base64.RawURLEncoding.EncodeToString(cifrado)
	}
	out.Fornecedor = FornecedorXML{Documento: doc, Nome: inf.Emit.XNome, Fantasia: inf.Emit.XFant, IE: inf.Emit.IE}
	out.Frete = s2(num.DecOuZero(inf.Total.ICMSTot.VFrete))
	out.Total = s2(num.DecOuZero(inf.Total.ICMSTot.VNF))
	for _, d := range inf.Cobr.Dup {
		out.Parcelas = append(out.Parcelas, ParcelaInput{Vencimento: d.DVenc, Valor: s2(num.DecOuZero(d.VDup)), Forma: "boleto"})
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		cfg, err := lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		var dup *int64
		if err := tx.QueryRow(ctx, `SELECT numero FROM compras WHERE nfe_chave = $1 AND deleted_at IS NULL LIMIT 1`, out.NFeChave).Scan(&dup); err == nil {
			out.JaImportada = dup
		}
		var fid uuid.UUID
		if doc != "" && tx.QueryRow(ctx, `SELECT id FROM pessoas WHERE papel = 'fornecedor' AND documento = $1 AND deleted_at IS NULL LIMIT 1`, doc).Scan(&fid) == nil {
			out.Fornecedor.ID = &fid
			if sc, err := cadastros.SituacaoCompra(ctx, tx, fid); err != nil {
				return err
			} else if sc.Situacao != cadastros.CompraLiberado {
				out.Fornecedor.Compra = &sc
			}
		}
		if t := br.Doc(inf.Transp.Transporta.CNPJ); t != "" {
			var tid uuid.UUID
			if tx.QueryRow(ctx, `SELECT id FROM pessoas WHERE papel = 'transportadora' AND documento = $1 AND deleted_at IS NULL LIMIT 1`, t).Scan(&tid) == nil {
				out.TransportadoraID = &tid
			}
		}
		for _, d := range inf.Det {
			p := d.Prod
			nItem, _ := nfexml.Int(d.NItem) // já conferido em lerNFeCompra
			q := num.DecOuZero(p.QCom)
			valor := num.DecOuZero(p.VProd)
			if cfg.XMLFrete {
				valor = valor.Add(num.DecOuZero(p.VFrete))
			}
			if cfg.XMLDesconto {
				valor = valor.Sub(num.DecOuZero(p.VDesc))
			}
			if cfg.XMLOutras {
				valor = valor.Add(num.DecOuZero(p.VOutro))
			}
			if cfg.XMLImpostos {
				valor = valor.Add(num.DecOuZero(p.VSeg)).Add(somaTags(d.Imposto.Inner, "vICMSST", "vIPI", "vII"))
			}
			custo := decimal.Zero
			if q.IsPositive() {
				custo = valor.Div(q).Round(4)
			}
			ean := p.CEAN
			if ean == "SEM GTIN" {
				ean = ""
			}
			it := ItemXML{NItemXML: nItem, Codigo: p.CProd, EAN: ean, Nome: p.XProd, NCM: p.NCM, CEST: p.CEST, Unidade: p.UCom, Quantidade: q.String(), CustoUnit: custo.String(), ValorNota: s2(num.DecOuZero(p.VProd)), DescontoNota: s2(num.DecOuZero(p.VDesc))}
			var iid uuid.UUID
			var nome string
			var err error
			var emb *embXML
			eanTrib := p.CEANTrib
			if eanTrib == "SEM GTIN" || eanTrib == ean {
				eanTrib = ""
			}
			switch {
			case cfg.XMLVincular == "codigo_fornecedor" && cfg.XMLVincularCodigo != "": // sem certeza não vincula, nem por nome
				iid, nome, err = achaPorCodigoProdutoXML(ctx, tx, out.Fornecedor.ID, strings.TrimSpace(p.CProd), []string{ean, eanTrib}, p.XProd, cfg.XMLVincularCodigo == "codigo_nome")
			case cfg.XMLVincular == "ean" && (ean != "" || eanTrib != ""):
				// OE-10: o código da caixa (cEAN) acha a embalagem; o EAN tributável (cEANTrib), a unidade dentro da caixa
				err = pgx.ErrNoRows
				for i, cod := range []string{ean, eanTrib} {
					if cod == "" {
						continue
					}
					emb, iid, nome, err = achaPorCodigoXML(ctx, tx, cod)
					if err == nil {
						if i == 1 { // casou pelo tributável: a quantidade e o custo são os da unidade tributável
							if qt := num.DecOuZero(p.QTrib); qt.IsPositive() {
								it.Quantidade, it.CustoUnit = qt.String(), valor.Div(qt).Round(4).String()
								if u := strings.TrimSpace(p.UTrib); u != "" {
									it.Unidade = u
								}
							}
						}
						break
					}
					if err != pgx.ErrNoRows {
						return err
					}
				}
			case cfg.XMLVincular == "codigo_fornecedor" && out.Fornecedor.ID != nil:
				err = tx.QueryRow(ctx, `SELECT i.id, i.nome FROM item_fornecedores f JOIN itens i ON i.id = f.item_id
					WHERE f.fornecedor_id = $1 AND f.codigo_no_fornecedor = $2 AND i.deleted_at IS NULL LIMIT 1`, *out.Fornecedor.ID, p.CProd).Scan(&iid, &nome)
			default:
				err = tx.QueryRow(ctx, `SELECT id, nome FROM itens WHERE busca LIKE $1 AND tipo = 'produto' AND deleted_at IS NULL AND NOT possui_variacoes
					ORDER BY length(nome) LIMIT 1`, db.Contem(br.Normalize(p.XProd))).Scan(&iid, &nome)
			}
			if err == nil {
				id := iid
				it.ItemID, it.ItemNome = &id, nome
				if emb == nil { // pelo código do fornecedor ou pelo nome: a unidade comercial da nota (CX, FD) pode ser uma embalagem
					if emb, err = achaPorUnidadeXML(ctx, tx, iid, it.Unidade); err != nil {
						return err
					}
				}
				it.EmbalagemFator = "1"
				if emb != nil {
					it.EmbalagemID, it.EmbalagemSigla, it.EmbalagemFator = &emb.id, emb.sigla, emb.fator
				}
				if err := tx.QueryRow(ctx, `SELECT controla_lote, `+anexo.FotoItem("i.id", "i.pai_id")+` FROM itens i WHERE i.id = $1`, iid).Scan(&it.ControlaLote, &it.FotoID); err != nil {
					return err
				}
			}
			// OE-26: a nota que traz o rastro vira uma linha por lote (a quantidade de cada lote), quando a soma bate com a da linha
			rastros, soma := p.Rastro, decimal.Zero
			for _, r := range rastros {
				soma = soma.Add(num.DecOuZero(r.QLote))
			}
			if len(rastros) > 0 && soma.Equal(q) && q.IsPositive() {
				for _, r := range rastros {
					l := it
					l.Quantidade = num.DecOuZero(r.QLote).String()
					l.ValorNota = s2(num.DecOuZero(p.VProd).Mul(num.DecOuZero(r.QLote)).Div(q))
					l.DescontoNota = s2(num.DecOuZero(p.VDesc).Mul(num.DecOuZero(r.QLote)).Div(q))
					l.Lote, l.Validade, l.Fabricacao = movimento.NormalizarCodigo(r.NLote), dataXML(r.DVal), dataXML(r.DFab)
					out.Itens = append(out.Itens, l)
				}
				continue
			}
			out.Itens = append(out.Itens, it)
		}
		return nil
	})
	return out, err
}

// dataXML lê a data do XML (AAAA-MM-DD, ou com hora); vazio se não for uma data.
func dataXML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		if _, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return s[:10]
		}
	}
	return ""
}

type embXML struct {
	id           uuid.UUID
	sigla, fator string
}

// achaPorCodigoXML acha o produto de um código da nota: primeiro o de uma embalagem (a caixa), depois o do produto ou o interno.
func achaPorCodigoXML(ctx context.Context, tx pgx.Tx, codigo string) (*embXML, uuid.UUID, string, error) {
	var iid uuid.UUID
	var nome string
	e := &embXML{}
	err := tx.QueryRow(ctx, `SELECT i.id, i.nome, b.id, b.sigla, b.fator::text FROM item_embalagens b JOIN itens i ON i.id = b.item_id
		WHERE b.codigo_barras = $1 AND b.uso IN ('compra', 'ambos') AND i.deleted_at IS NULL AND NOT i.possui_variacoes LIMIT 1`, codigo).Scan(&iid, &nome, &e.id, &e.sigla, &e.fator)
	if err == nil {
		e.fator = num.SemZeros(e.fator)
		return e, iid, nome, nil
	}
	if err != pgx.ErrNoRows {
		return nil, iid, nome, err
	}
	err = tx.QueryRow(ctx, `SELECT id, nome FROM itens WHERE (codigo_barras = $1 OR codigo = $1) AND deleted_at IS NULL AND NOT possui_variacoes LIMIT 1`, codigo).Scan(&iid, &nome)
	return nil, iid, nome, err
}

// codigoCurtoXML: código de produto abaixo deste tamanho costuma ser digitado à mão («1», «100») e coincide por acaso com o de um
// fornecedor; sozinho, não vincula.
const codigoCurtoXML = 6

// achaPorCodigoProdutoXML serve a «Código do produto» e «Código e nome». O código já registrado para o fornecedor vale primeiro; só
// depois o da nota é procurado no código dos produtos. Sem certeza, não vincula (pgx.ErrNoRows): nome diferente em «código e nome»
// e, pelo código sozinho, código que também é de outro cadastro, EAN que contradiz o do produto, ou código curto sem nome nem EAN
// que confirmem.
func achaPorCodigoProdutoXML(ctx context.Context, tx pgx.Tx, fornecedor *uuid.UUID, codigo string, eans []string, nomeNota string, comNome bool) (uuid.UUID, string, error) {
	var iid uuid.UUID
	var nome string
	if codigo == "" {
		return iid, nome, pgx.ErrNoRows
	}
	if fornecedor != nil {
		rows, err := tx.Query(ctx, `SELECT i.id, i.nome FROM item_fornecedores f JOIN itens i ON i.id = f.item_id
			WHERE f.fornecedor_id = $1 AND f.codigo_no_fornecedor = $2 AND i.deleted_at IS NULL LIMIT 2`, *fornecedor, codigo)
		if err != nil {
			return iid, nome, err
		}
		n := 0
		for rows.Next() {
			if err := rows.Scan(&iid, &nome); err != nil {
				rows.Close()
				return uuid.Nil, "", err
			}
			n++
		}
		if err := rows.Err(); err != nil {
			return uuid.Nil, "", err
		}
		if n == 1 {
			return iid, nome, nil
		}
		if n > 1 { // o mesmo código do fornecedor em dois produtos
			return uuid.Nil, "", pgx.ErrNoRows
		}
	}
	notaEANs := []string{}
	for _, e := range eans {
		if e != "" {
			notaEANs = append(notaEANs, e)
		}
	}
	var eanIgual, temBarras, deOutro bool
	err := tx.QueryRow(ctx, `SELECT i.id, i.nome,
			coalesce(i.codigo_barras = ANY($2), false) OR EXISTS (SELECT 1 FROM item_embalagens b WHERE b.item_id = i.id AND b.codigo_barras = ANY($2)),
			coalesce(i.codigo_barras, '') <> '',
			EXISTS (SELECT 1 FROM item_fornecedores f WHERE f.codigo_no_fornecedor = $1 AND f.item_id <> i.id)
				OR EXISTS (SELECT 1 FROM item_fornecedores f WHERE f.fornecedor_id = $3 AND f.item_id = i.id AND coalesce(f.codigo_no_fornecedor, '') NOT IN ('', $1))
				OR EXISTS (SELECT 1 FROM itens o WHERE o.codigo_barras = $1 AND o.id <> i.id AND o.deleted_at IS NULL)
				OR EXISTS (SELECT 1 FROM item_embalagens b JOIN itens o ON o.id = b.item_id WHERE b.codigo_barras = $1 AND o.id <> i.id AND o.deleted_at IS NULL)
		FROM itens i WHERE i.codigo = $1 AND i.tipo = 'produto' AND i.deleted_at IS NULL AND NOT i.possui_variacoes`, codigo, notaEANs, fornecedor).
		Scan(&iid, &nome, &eanIgual, &temBarras, &deOutro)
	if err != nil {
		return uuid.Nil, "", err
	}
	if temBarras && len(notaEANs) > 0 && !eanIgual { // o EAN contradiz: nem código e nome iguais bastam (sabor, tamanho)
		return uuid.Nil, "", pgx.ErrNoRows
	}
	if br.Normalize(nome) == br.Normalize(nomeNota) {
		return iid, nome, nil
	}
	if comNome || deOutro || (!eanIgual && len(codigo) < codigoCurtoXML) {
		return uuid.Nil, "", pgx.ErrNoRows
	}
	return iid, nome, nil
}

// achaPorUnidadeXML procura, no produto já vinculado, a embalagem de compra com a sigla da unidade comercial da nota (uCom).
// Só vale se a unidade da nota não é a unidade base do produto.
func achaPorUnidadeXML(ctx context.Context, tx pgx.Tx, itemID uuid.UUID, uCom string) (*embXML, error) {
	uCom = strings.ToUpper(strings.TrimSpace(uCom))
	if uCom == "" {
		return nil, nil
	}
	e := &embXML{}
	err := tx.QueryRow(ctx, `SELECT b.id, b.sigla, b.fator::text FROM item_embalagens b JOIN itens i ON i.id = b.item_id
		LEFT JOIN unidades u ON u.id = i.unidade_id
		WHERE b.item_id = $1 AND upper(b.sigla) = $2 AND b.uso IN ('compra', 'ambos') AND upper(coalesce(u.sigla, '')) <> $2 LIMIT 1`, itemID, uCom).Scan(&e.id, &e.sigla, &e.fator)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	e.fator = num.SemZeros(e.fator)
	return e, err
}

// A prévia não grava a compra nem o XML. O cofre permite levar o resultado ao
// salvamento sem aceitar um status arbitrário informado pelo cliente.
func contextoComprovanteXML(tenant, loja uuid.UUID, chave, documento string) string {
	return "compra:verificacao-xml:" + tenant.String() + ":" + loja.String() + ":" + br.Doc(chave) + ":" + br.Doc(documento)
}

type comprovanteCompraXML struct {
	Verificacao *sefaz.VerificacaoXML `json:"verificacao"`
	XML         []byte                `json:"xml"`
}

func (s *Service) abrirComprovanteXML(token, contexto string) (*sefaz.VerificacaoXML, string) {
	if token == "" {
		return nil, ""
	}
	cifrado, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil, ""
	}
	dados, err := s.cofre.Decifrar(cifrado, contexto)
	if err != nil {
		return nil, ""
	}
	var comprovante comprovanteCompraXML
	if json.Unmarshal(dados, &comprovante) == nil && comprovante.Verificacao != nil {
		return comprovante.Verificacao, string(comprovante.XML)
	}
	var v sefaz.VerificacaoXML
	if json.Unmarshal(dados, &v) != nil {
		return nil, ""
	}
	return &v, ""
}
