package itens

// OE-10: embalagens (caixa, fardo, pacote) e vários códigos de barras por produto.
//
// O estoque fica sempre na unidade base do produto (`itens.unidade_id`). A embalagem diz quantas unidades base ela contém (`fator`)
// e só converte a quantidade na compra, na venda, na leitura do código e na etiqueta. O código de barras do próprio produto
// (`itens.codigo_barras`) é o da unidade; as embalagens trazem os códigos adicionais (o da caixa, o do fardo) e podem ter preço.
//
// A "unidade de compra" e o "fator de compra" do cadastro (OE-02) são a embalagem de compra: `item_embalagens.legado` é a que o
// cadastro mantém e `recalcularCompraLegada` leva a embalagem padrão de compra de volta para `itens.fator_compra`.

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// permLerEmbalagens: quem vende ou compra precisa das embalagens do produto para escolher a unidade da linha.
const permLerEmbalagens = "itens.produtos.ver|vendas.vendas.criar|vendas.vendas.editar|vendas.orcamentos.criar|vendas.orcamentos.editar|estoque.compras.criar|estoque.compras.editar"

// Embalagem é uma forma de comprar ou vender o produto: contém `fator` unidades base e tem (ou não) código de barras e preço.
type Embalagem struct {
	ID           uuid.UUID `json:"id"`
	ItemID       uuid.UUID `json:"item_id"`
	Nome         string    `json:"nome"`
	Sigla        string    `json:"sigla"`
	Fator        string    `json:"fator" doc:"Quantas unidades base a embalagem contém"`
	CodigoBarras string    `json:"codigo_barras" doc:"EAN/GTIN ou código interno; vazio: sem código"`
	PrecoVenda   string    `json:"preco_venda" doc:"Preço da embalagem; vazio: preço da unidade × fator"`
	Uso          string    `json:"uso" enum:"compra,venda,ambos"`
	PadraoCompra bool      `json:"padrao_compra"`
	PadraoVenda  bool      `json:"padrao_venda"`
	Legado       bool      `json:"legado" doc:"Definido pela unidade de compra do cadastro do produto"`
}

// EmbalagemInput é o que se grava ao criar ou editar uma embalagem.
type EmbalagemInput struct {
	edicao.Precondicao
	Nome         string `json:"nome" maxLength:"60" jsonschema:"nome da embalagem, ex.: Caixa com 12"`
	Sigla        string `json:"sigla" maxLength:"12" jsonschema:"sigla da embalagem, ex.: CX"`
	Fator        string `json:"fator" doc:"Quantas unidades base a embalagem contém (maior que zero)"`
	CodigoBarras string `json:"codigo_barras,omitempty" required:"false" maxLength:"40" jsonschema:"código de barras da embalagem (EAN/GTIN)"`
	PrecoVenda   string `json:"preco_venda,omitempty" required:"false" doc:"Vazio: preço da unidade × fator" jsonschema:"Preço de venda em reais, texto decimal (vírgula também é aceita; no máximo 2 casas). Vazio: preço da unidade × fator"`
	Uso          string `json:"uso,omitempty" required:"false" enum:"compra,venda,ambos," doc:"Vazio: ambos" jsonschema:"Valores: compra, venda ou ambos. Vazio: ambos"`
	PadraoCompra bool   `json:"padrao_compra,omitempty" required:"false" jsonschema:"true: embalagem padrão na compra"`
	PadraoVenda  bool   `json:"padrao_venda,omitempty" required:"false" jsonschema:"true: embalagem padrão na venda"`
}

// EmbalagensItem é a ficha de embalagens de um produto: a unidade base e as embalagens (sem a unidade, que é implícita).
type EmbalagensItem struct {
	AtualizadoEm    *time.Time  `json:"atualizado_em,omitempty" doc:"Versão após gravação que atualiza o produto"`
	ItemID          uuid.UUID   `json:"item_id"`
	Nome            string      `json:"nome"`
	UnidadeSigla    string      `json:"unidade_sigla"`
	CodigoBarras    string      `json:"codigo_barras" doc:"Código da unidade (o do cadastro do produto)"`
	FatorCompra     string      `json:"fator_compra" doc:"O fator da unidade de compra do cadastro (OE-02): o da embalagem padrão de compra, ou 1"`
	UnidadeCompraID *uuid.UUID  `json:"unidade_compra_id"`
	Embalagens      []Embalagem `json:"embalagens"`
}

const colunasEmbalagem = `e.id, e.item_id, e.nome, e.sigla, e.fator::text, coalesce(e.codigo_barras, ''), coalesce(e.preco_venda::text, ''), e.uso, e.padrao_compra, e.padrao_venda, e.legado`

func lerEmbalagem(r pgx.Row) (Embalagem, error) {
	var e Embalagem
	err := r.Scan(&e.ID, &e.ItemID, &e.Nome, &e.Sigla, &e.Fator, &e.CodigoBarras, &e.PrecoVenda, &e.Uso, &e.PadraoCompra, &e.PadraoVenda, &e.Legado)
	e.Fator = num.SemZeros(e.Fator)
	return e, err
}

func embalagensDe(ctx context.Context, tx pgx.Tx, itemID uuid.UUID) ([]Embalagem, error) {
	rows, err := tx.Query(ctx, `SELECT `+colunasEmbalagem+` FROM item_embalagens e WHERE e.item_id = $1 ORDER BY e.fator, e.nome`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Embalagem{}
	for rows.Next() {
		e, err := lerEmbalagem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EmbalagensDoItem lê as embalagens de um produto (a tela do cadastro, a linha de venda e a de compra usam esta mesma leitura).
func (s *Service) EmbalagensDoItem(ctx context.Context, itemID uuid.UUID) (EmbalagensItem, error) {
	if err := perms.Require(ctx, permLerEmbalagens); err != nil {
		return EmbalagensItem{}, err
	}
	var out EmbalagensItem
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = fichaEmbalagens(ctx, tx, itemID)
		return err
	})
	return out, err
}

func fichaEmbalagens(ctx context.Context, tx pgx.Tx, itemID uuid.UUID) (EmbalagensItem, error) {
	out := EmbalagensItem{ItemID: itemID}
	err := tx.QueryRow(ctx, `SELECT i.nome, coalesce(u.sigla, ''), coalesce(i.codigo_barras, ''), i.fator_compra::text, i.unidade_compra_id
		FROM itens i LEFT JOIN unidades u ON u.id = i.unidade_id WHERE i.id = $1 AND i.tipo = 'produto' AND i.deleted_at IS NULL`, itemID).
		Scan(&out.Nome, &out.UnidadeSigla, &out.CodigoBarras, &out.FatorCompra, &out.UnidadeCompraID)
	if err == pgx.ErrNoRows {
		return out, apperr.NotFound("Produto")
	}
	if err != nil {
		return out, err
	}
	out.FatorCompra = num.SemZeros(out.FatorCompra)
	out.Embalagens, err = embalagensDe(ctx, tx, itemID)
	return out, err
}

// gtinOK confere o dígito verificador de um código só de dígitos com 8, 12, 13 ou 14 posições (GTIN-8/12/13/14). Outros tamanhos
// são código interno e passam.
func gtinOK(c string) bool {
	if n := len(c); n != 8 && n != 12 && n != 13 && n != 14 {
		return true
	}
	soma := 0
	for i := len(c) - 2; i >= 0; i-- {
		d := int(c[i] - '0')
		if (len(c)-2-i)%2 == 0 {
			d *= 3
		}
		soma += d
	}
	return (10-soma%10)%10 == int(c[len(c)-1]-'0')
}

// GTINValido diz se o código só de dígitos fecha o dígito verificador do GTIN (8, 12, 13 ou 14 posições). Outros tamanhos e códigos
// com letras não são GTIN e passam. A pré-validação da nota (fiscal/notas) usa esta mesma conferência do cadastro.
func GTINValido(c string) bool { return !br.SoDigitos(c) || gtinOK(c) }

// donoDoCodigo diz a quem pertence um código (produto, variação, embalagem), ignorando o produto e a embalagem informados.
// Vazio quando está livre. O código interno de um produto (`itens.codigo`) também conta: a leitura casa pelos dois.
func donoDoCodigo(ctx context.Context, tx pgx.Tx, codigo string, itemID, embalagemID uuid.UUID) (string, error) {
	var nome string
	err := tx.QueryRow(ctx, `SELECT nome FROM itens WHERE (codigo_barras = $1 OR codigo = $1) AND id <> $2 AND deleted_at IS NULL LIMIT 1`, codigo, itemID).Scan(&nome)
	if err == nil {
		return nome + " (produto)", nil
	}
	if err != pgx.ErrNoRows {
		return "", err
	}
	var emb string
	err = tx.QueryRow(ctx, `SELECT i.nome, e.nome FROM item_embalagens e JOIN itens i ON i.id = e.item_id
		WHERE e.codigo_barras = $1 AND e.id <> $2 LIMIT 1`, codigo, embalagemID).Scan(&nome, &emb)
	if err == nil {
		return nome + " (embalagem “" + emb + "”)", nil
	}
	if err != pgx.ErrNoRows {
		return "", err
	}
	// o código da unidade do próprio produto
	var proprio bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM itens WHERE id = $1 AND (codigo_barras = $2 OR codigo = $2))`, itemID, codigo).Scan(&proprio); err != nil {
		return "", err
	}
	if proprio {
		return "este mesmo produto (código da unidade)", nil
	}
	return "", nil
}

type embalagemNormalizada struct {
	nome, sigla, uso string
	fator            decimal.Decimal
	codigo           *string
	preco            *string
	padraoC, padraoV bool
}

func normalizarEmbalagem(ctx context.Context, tx pgx.Tx, in EmbalagemInput, itemID, embalagemID uuid.UUID) (embalagemNormalizada, error) {
	f := apperr.Fields{}
	n := embalagemNormalizada{nome: strings.TrimSpace(in.Nome), sigla: strings.ToUpper(strings.TrimSpace(in.Sigla)), uso: in.Uso, padraoC: in.PadraoCompra, padraoV: in.PadraoVenda}
	if n.nome == "" {
		f.Add("nome", "Informe o nome da embalagem.")
	}
	if n.sigla == "" {
		f.Add("sigla", "Informe a sigla da embalagem.")
	} else if len([]rune(n.sigla)) > 12 {
		f.Add("sigla", "Use até 12 caracteres.")
	}
	if n.uso == "" {
		n.uso = "ambos"
	}
	if n.uso != "compra" && n.uso != "venda" && n.uso != "ambos" {
		f.Add("uso", "Escolha compra, venda ou ambos.")
	}
	n.fator = num.Dec(f, "fator", in.Fator)
	if !n.fator.IsPositive() {
		f.Add("fator", "Informe quanto a embalagem contém (maior que zero).")
	}
	if n.padraoC && n.uso == "venda" {
		f.Add("padrao_compra", "Uma embalagem só de venda não pode ser o padrão de compra.")
	}
	if n.padraoV && n.uso == "compra" {
		f.Add("padrao_venda", "Uma embalagem só de compra não pode ser o padrão de venda.")
	}
	if c := strings.TrimSpace(in.CodigoBarras); c != "" {
		if br.SoDigitos(c) && !gtinOK(c) {
			f.Add("codigo_barras", "Código de barras inválido (o dígito verificador não confere).")
		} else if dono, err := donoDoCodigo(ctx, tx, c, itemID, embalagemID); err != nil {
			return n, err
		} else if dono != "" {
			f.Add("codigo_barras", "Este código já pertence a "+dono+". Cada código é válido para apenas um produto.")
		}
		n.codigo = &c
	}
	if p := strings.TrimSpace(in.PrecoVenda); p != "" {
		d := num.Dec(f, "preco_venda", p)
		if d.IsNegative() {
			f.Add("preco_venda", "O preço não pode ser negativo.")
		}
		v := d.Round(2).String()
		n.preco = &v
	}
	return n, f.Err()
}

// bloquearProdutoEmbalagem confere que o produto existe, é produto simples (sem variações) e devolve a versão com a linha bloqueada.
func bloquearProdutoEmbalagem(ctx context.Context, tx pgx.Tx, itemID uuid.UUID) (time.Time, error) {
	var atual time.Time
	var variacoes bool
	err := tx.QueryRow(ctx, `SELECT updated_at, possui_variacoes FROM itens WHERE id = $1 AND tipo = 'produto' AND deleted_at IS NULL FOR UPDATE`, itemID).Scan(&atual, &variacoes)
	if err == pgx.ErrNoRows {
		return time.Time{}, apperr.NotFound("Produto")
	}
	if err != nil {
		return time.Time{}, err
	}
	if variacoes {
		return time.Time{}, apperr.InvalidMsg("Produto com variações: cadastre as embalagens em cada variação, não no produto pai.")
	}
	return atual, nil
}

// CriarEmbalagem acrescenta uma embalagem ao produto.
func (s *Service) CriarEmbalagem(ctx context.Context, itemID uuid.UUID, in EmbalagemInput) (EmbalagensItem, error) {
	return s.gravarEmbalagem(ctx, itemID, uuid.Nil, in)
}

// AtualizarEmbalagem edita uma embalagem do produto.
func (s *Service) AtualizarEmbalagem(ctx context.Context, itemID, id uuid.UUID, in EmbalagemInput) (EmbalagensItem, error) {
	return s.gravarEmbalagem(ctx, itemID, id, in)
}

func (s *Service) gravarEmbalagem(ctx context.Context, itemID, id uuid.UUID, in EmbalagemInput) (EmbalagensItem, error) {
	if err := perms.Require(ctx, "itens.produtos.editar"); err != nil {
		return EmbalagensItem{}, err
	}
	var out EmbalagensItem
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := bloquearProdutoEmbalagem(ctx, tx, itemID)
		if err != nil {
			return err
		}
		var antes *Embalagem
		if id != uuid.Nil {
			e, err := lerEmbalagem(tx.QueryRow(ctx, `SELECT `+colunasEmbalagem+` FROM item_embalagens e WHERE e.id = $1 AND e.item_id = $2`, id, itemID))
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Embalagem")
			}
			if err != nil {
				return err
			}
			antes = &e
		}
		n, err := normalizarEmbalagem(ctx, tx, in, itemID, id)
		if err != nil {
			return err
		}
		mudaCompra := n.padraoC || (antes != nil && antes.PadraoCompra)
		if mudaCompra {
			if err := edicao.Conferir(in.Versao, atual); err != nil {
				return err
			}
		}
		var siglaEm bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM item_embalagens WHERE item_id = $1 AND lower(sigla) = lower($2) AND id <> $3)`, itemID, n.sigla, id).Scan(&siglaEm); err != nil {
			return err
		}
		if siglaEm {
			return apperr.Invalid(map[string]string{"sigla": "Este produto já tem uma embalagem com essa sigla."})
		}
		// um só padrão de cada tipo por produto: quem ganha o padrão tira do outro
		if n.padraoC {
			if _, err := tx.Exec(ctx, `UPDATE item_embalagens SET padrao_compra = false, updated_at = now() WHERE item_id = $1 AND id <> $2 AND padrao_compra`, itemID, id); err != nil {
				return err
			}
		}
		if n.padraoV {
			if _, err := tx.Exec(ctx, `UPDATE item_embalagens SET padrao_venda = false, updated_at = now() WHERE item_id = $1 AND id <> $2 AND padrao_venda`, itemID, id); err != nil {
				return err
			}
		}
		if antes == nil {
			id = uuid.Must(uuid.NewV7())
			_, err = tx.Exec(ctx, `INSERT INTO item_embalagens (id, tenant_id, item_id, nome, sigla, fator, codigo_barras, preco_venda, uso, padrao_compra, padrao_venda)
				VALUES ($1, app_tenant(), $2, $3, $4, $5::numeric, $6, $7::numeric, $8, $9, $10)`, id, itemID, n.nome, n.sigla, n.fator.String(), n.codigo, n.preco, n.uso, n.padraoC, n.padraoV)
		} else {
			// a embalagem editada à mão deixa de ser a que o cadastro mantém (a unidade de compra não a sobrescreve mais)
			_, err = tx.Exec(ctx, `UPDATE item_embalagens SET nome=$3, sigla=$4, fator=$5::numeric, codigo_barras=$6, preco_venda=$7::numeric, uso=$8,
				padrao_compra=$9, padrao_venda=$10, legado=false, updated_at=now() WHERE id=$1 AND item_id=$2`,
				id, itemID, n.nome, n.sigla, n.fator.String(), n.codigo, n.preco, n.uso, n.padraoC, n.padraoV)
		}
		if err != nil {
			return err
		}
		var atualizado *time.Time
		if mudaCompra {
			atualizado, err = recalcularCompraLegada(ctx, tx, itemID, in.Versao != nil)
			if err != nil {
				return err
			}
		}
		acao := "embalagem_criada"
		if antes != nil {
			acao = "embalagem_alterada"
		}
		if err := audit.Log(ctx, tx, string(Produto), itemID, acao, map[string]any{"embalagem": n.nome, "sigla": n.sigla, "fator": n.fator.String()}); err != nil {
			return err
		}
		out, err = fichaEmbalagens(ctx, tx, itemID)
		out.AtualizadoEm = atualizado
		return err
	})
	return out, err
}

// ExcluirEmbalagem tira uma embalagem do produto. As linhas de compra e de venda já feitas guardam a sigla e o fator da época.
func (s *Service) ExcluirEmbalagem(ctx context.Context, itemID, id uuid.UUID, versao *time.Time) (EmbalagensItem, error) {
	if err := perms.Require(ctx, "itens.produtos.editar"); err != nil {
		return EmbalagensItem{}, err
	}
	var out EmbalagensItem
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var atual time.Time
		if err := tx.QueryRow(ctx, `SELECT updated_at FROM itens WHERE id = $1 FOR UPDATE`, itemID).Scan(&atual); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Embalagem")
			}
			return err
		}
		var padraoC bool
		var nome string
		err := tx.QueryRow(ctx, `DELETE FROM item_embalagens WHERE id = $1 AND item_id = $2 RETURNING padrao_compra, nome`, id, itemID).Scan(&padraoC, &nome)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Embalagem")
		}
		if err != nil {
			return err
		}
		var atualizado *time.Time
		if padraoC {
			if err := edicao.Conferir(versao, atual); err != nil {
				return err
			}
			atualizado, err = recalcularCompraLegada(ctx, tx, itemID, versao != nil)
			if err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, string(Produto), itemID, "embalagem_removida", map[string]any{"embalagem": nome}); err != nil {
			return err
		}
		out, err = fichaEmbalagens(ctx, tx, itemID)
		out.AtualizadoEm = atualizado
		return err
	})
	return out, err
}

// recalcularCompraLegada leva a embalagem padrão de compra para os campos do cadastro (unidade de compra e fator), que o OE-02 e
// a reposição leem. Sem padrão de compra, volta a "compro na mesma unidade da venda".
func recalcularCompraLegada(ctx context.Context, tx pgx.Tx, itemID uuid.UUID, versionado bool) (*time.Time, error) {
	var atualizado time.Time
	err := tx.QueryRow(ctx, `UPDATE itens SET
			fator_compra = coalesce((SELECT e.fator FROM item_embalagens e WHERE e.item_id = $1 AND e.padrao_compra), 1),
			unidade_compra_id = (SELECT e.unidade_id FROM item_embalagens e WHERE e.item_id = $1 AND e.padrao_compra),
			updated_at = CASE WHEN $2 THEN now() ELSE updated_at END
		WHERE id = $1 RETURNING updated_at`, itemID, versionado).Scan(&atualizado)
	return &atualizado, err
}

// sincronizarCompraLegada leva a "unidade de compra" e o "fator de compra" do cadastro do produto para a embalagem de compra
// (`legado`): cria ou atualiza com fator maior que 1 e tira quando volta a 1. Não mexe nas embalagens que o usuário editou à mão.
func sincronizarCompraLegada(ctx context.Context, tx pgx.Tx, itemID uuid.UUID, unidadeCompra *uuid.UUID, fator decimal.Decimal) error {
	if unidadeCompra == nil || !fator.GreaterThan(decimal.NewFromInt(1)) {
		_, err := tx.Exec(ctx, `DELETE FROM item_embalagens WHERE item_id = $1 AND legado`, itemID)
		return err
	}
	var nome, sigla string
	if err := tx.QueryRow(ctx, `SELECT nome, sigla FROM unidades WHERE id = $1`, *unidadeCompra).Scan(&nome, &sigla); err != nil {
		return err
	}
	sigla = strings.ToUpper(strings.TrimSpace(sigla))
	tag, err := tx.Exec(ctx, `UPDATE item_embalagens SET fator = $2::numeric, nome = CASE WHEN unidade_id IS DISTINCT FROM $3 THEN $4 ELSE nome END,
			sigla = CASE WHEN unidade_id IS DISTINCT FROM $3 THEN $5 ELSE sigla END, unidade_id = $3, updated_at = now()
		WHERE item_id = $1 AND legado AND (fator <> $2::numeric OR unidade_id IS DISTINCT FROM $3)`, itemID, fator.String(), *unidadeCompra, nome, sigla)
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	var existe bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM item_embalagens WHERE item_id = $1 AND (legado OR lower(sigla) = lower($2)))`, itemID, sigla).Scan(&existe); err != nil {
		return err
	}
	if existe { // já tem a embalagem do cadastro (sem mudança) ou outra com essa sigla: não duplica
		return nil
	}
	_, err = tx.Exec(ctx, `INSERT INTO item_embalagens (id, tenant_id, item_id, nome, sigla, fator, uso, padrao_compra, unidade_id, legado)
		VALUES ($1, app_tenant(), $2, $3, $4, $5::numeric, 'compra', NOT EXISTS(SELECT 1 FROM item_embalagens WHERE item_id = $2 AND padrao_compra), $6, true)`,
		uuid.Must(uuid.NewV7()), itemID, nome, sigla, fator.String(), *unidadeCompra)
	return err
}

// ---------- Busca por código ----------

// CodigoResolvido é um produto que um código de barras (ou o código interno) identifica.
type CodigoResolvido struct {
	ItemID         uuid.UUID  `json:"item_id"`
	PaiID          *uuid.UUID `json:"pai_id,omitempty" required:"false" doc:"Produto pai, quando o código lido é de uma variação"`
	Nome           string     `json:"nome"`
	Codigo         string     `json:"codigo"`
	CodigoBarras   string     `json:"codigo_barras" doc:"Código da unidade do produto"`
	UnidadeSigla   string     `json:"unidade_sigla" doc:"Unidade base (a do estoque)"`
	Via            string     `json:"via" enum:"produto,embalagem,codigo_interno,embalagem_outro_uso" doc:"Tipo do código lido: código de barras do produto, de uma embalagem, código interno, ou de uma embalagem que não atende ao uso solicitado (nesse caso, retorna o produto sem a embalagem)"`
	EmbalagemID    *uuid.UUID `json:"embalagem_id"`
	EmbalagemNome  string     `json:"embalagem_nome"`
	EmbalagemSigla string     `json:"embalagem_sigla"`
	Fator          string     `json:"fator" doc:"Unidades base por embalagem lida (1 para o código do produto)"`
	PrecoEmbalagem string     `json:"preco_embalagem" doc:"Preço próprio da embalagem; vazio: unidade × fator"`
	Valor          string     `json:"valor" doc:"Preço da unidade (tabela padrão)"`
}

// ResolverCodigo acha o produto de um código lido (câmera, leitor ou digitado): o código de barras do produto, o de uma embalagem
// ou o código interno. O código que já é de uma embalagem traz a quantidade (o fator): ler a caixa com 12 traz o produto com 12.
// uso ("compra" ou "venda", vazio = qualquer) é onde o código foi lido: o de uma embalagem de outro uso acha o produto sem a
// embalagem (via `embalagem_outro_uso`), para a caixa só de compra não virar caixa numa venda.
// Mais de um resultado quer dizer que o código está repetido (cadastro antigo): quem chama pergunta qual.
func (s *Service) ResolverCodigo(ctx context.Context, codigo, uso string) ([]CodigoResolvido, error) {
	if err := perms.Require(ctx, permLerEmbalagens); err != nil {
		return nil, err
	}
	codigo = strings.TrimSpace(codigo)
	if uso != "" && uso != "compra" && uso != "venda" {
		return nil, apperr.InvalidMsg("uso deve ser compra ou venda")
	}
	out := []CodigoResolvido{}
	if codigo == "" {
		return out, nil
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = resolverCodigoTx(ctx, tx, codigo, uso)
		return err
	})
	return out, err
}

// resolverCodigoTx é a busca de ResolverCodigo numa transação de quem chama, sem conferir permissão (a importação de planilha usa).
func resolverCodigoTx(ctx context.Context, tx pgx.Tx, codigo, uso string) ([]CodigoResolvido, error) {
	out := []CodigoResolvido{}
	propria, err := TabelaPropriaTx(ctx, tx, authctx.Atual(ctx).LojaID)
	if err != nil {
		return nil, err
	}
	valor, args := PrecoNaLojaSQL(propria, "i.id", `coalesce((SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id WHERE p.item_id = i.id AND t.ativo ORDER BY t.padrao DESC LIMIT 1), i.valor_venda, 0)`, []any{codigo, uso})
	rows, err := tx.Query(ctx, `
		SELECT i.id, i.pai_id, i.nome, i.codigo, coalesce(i.codigo_barras, ''), coalesce(u.sigla, ''),
			CASE WHEN e.id IS NOT NULL THEN 'embalagem' WHEN i.codigo_barras = $1 THEN 'produto' WHEN i.codigo = $1 THEN 'codigo_interno' ELSE 'embalagem_outro_uso' END,
			e.id, coalesce(e.nome, ''), coalesce(e.sigla, ''), coalesce(e.fator, 1)::text, coalesce(e.preco_venda::text, ''),
			app_casas(`+valor+`,2)::text
		FROM itens i
		LEFT JOIN unidades u ON u.id = coalesce(i.unidade_id, (SELECT unidade_id FROM itens x WHERE x.id = i.pai_id))
		LEFT JOIN item_embalagens e ON e.item_id = i.id AND e.codigo_barras = $1 AND ($2 = '' OR e.uso IN ('ambos', $2))
		WHERE i.deleted_at IS NULL AND i.ativo AND NOT i.possui_variacoes AND i.tipo = 'produto'
		  AND (i.codigo_barras = $1 OR i.codigo = $1 OR EXISTS (SELECT 1 FROM item_embalagens x WHERE x.item_id = i.id AND x.codigo_barras = $1))
		ORDER BY (e.id IS NOT NULL) DESC, (i.codigo_barras = $1) DESC, i.nome LIMIT 20`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r CodigoResolvido
		if err := rows.Scan(&r.ItemID, &r.PaiID, &r.Nome, &r.Codigo, &r.CodigoBarras, &r.UnidadeSigla, &r.Via, &r.EmbalagemID, &r.EmbalagemNome, &r.EmbalagemSigla, &r.Fator, &r.PrecoEmbalagem, &r.Valor); err != nil {
			return nil, err
		}
		r.Fator = num.SemZeros(r.Fator)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------- Uso na compra e na venda ----------

// EmbalagemLinha é a embalagem escolhida numa linha de compra ou de venda.
type EmbalagemLinha struct {
	ID    uuid.UUID
	Nome  string
	Sigla string
	Fator decimal.Decimal
	Preco *decimal.Decimal // preço próprio; nil = preço da unidade × fator
}

// PrecoDe é o preço de uma embalagem: o próprio ou, sem ele, o da unidade × fator.
func (e EmbalagemLinha) PrecoDe(unidade decimal.Decimal) decimal.Decimal {
	if e.Preco != nil {
		return *e.Preco
	}
	return unidade.Mul(e.Fator)
}

// UnitarioBase é o preço da embalagem por unidade base, nas casas em que a linha é gravada.
func (e EmbalagemLinha) UnitarioBase(preco decimal.Decimal, p num.Precisao) decimal.Decimal {
	return preco.Div(e.Fator).Round(max(4, num.Casas(p.Valores, 4)))
}

// CasasQtdBase são as casas da quantidade de uma linha de embalagem na unidade base (nunca menos de 4).
func CasasQtdBase(p num.Precisao) int32 { return max(4, num.Casas(p.Quantidades, 3)) }

// PrecoNaTabela: valor do item na tabela (ou na padrão). `achou` falso = o item não tem preço nela.
func PrecoNaTabela(ctx context.Context, tx pgx.Tx, itemID uuid.UUID, tabela *uuid.UUID) (decimal.Decimal, *uuid.UUID, bool, error) {
	var v decimal.Decimal
	var tid uuid.UUID
	err := tx.QueryRow(ctx, `SELECT p.valor, p.tabela_id FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id
		WHERE p.item_id = $1 AND ($2::uuid IS NULL AND t.ativo OR p.tabela_id = $2) ORDER BY t.padrao DESC LIMIT 1`, itemID, tabela).Scan(&v, &tid)
	if err == pgx.ErrNoRows {
		if tabela == nil {
			return v, tabela, false, nil
		}
		// gestaoclick-63: a tabela própria de uma loja sem preço para o item segue a padrão; a linha continua na tabela pedida
		var padrao *decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT `+PrecoPadraoDaPropriaSQL("$1::uuid", "$2::uuid"), itemID, *tabela).Scan(&padrao); err != nil || padrao == nil {
			return v, tabela, false, err
		}
		return *padrao, tabela, true, nil
	}
	return v, &tid, err == nil, err
}

// EmbalagemDaLinha lê a embalagem escolhida numa linha e confere que é do produto e que serve ao uso ("compra" ou "venda").
// Quando não serve, volta a mensagem para o campo da linha (aviso de validação) e o erro vem nulo.
func EmbalagemDaLinha(ctx context.Context, tx pgx.Tx, itemID, id uuid.UUID, uso string) (EmbalagemLinha, string, error) {
	var e EmbalagemLinha
	var fator string
	var preco *string
	var usoEmb string
	err := tx.QueryRow(ctx, `SELECT id, nome, sigla, fator::text, preco_venda::text, uso FROM item_embalagens WHERE id = $1 AND item_id = $2`, id, itemID).
		Scan(&e.ID, &e.Nome, &e.Sigla, &fator, &preco, &usoEmb)
	if err == pgx.ErrNoRows {
		return e, "Esta embalagem não é do produto escolhido.", nil
	}
	if err != nil {
		return e, "", err
	}
	if usoEmb != "ambos" && usoEmb != uso {
		return e, "A embalagem " + e.Nome + " não é usada em " + uso + ".", nil
	}
	e.Fator = num.DecOuZero(fator)
	if preco != nil {
		p := num.DecOuZero(*preco)
		e.Preco = &p
	}
	return e, "", nil
}
