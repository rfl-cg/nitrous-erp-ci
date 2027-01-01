// Package numeracao é a regra única de numeração de documentos e códigos de cadastro (CF-06).
//
// Todos os caminhos que reservam, gravam ou ajustam um número passam por aqui: reserva automática (Proximo),
// número digitado à mão (ReservarManual), códigos de cadastro (ProximoCadastro/ProximosCadastro) e o ajuste do
// último número (Definir). Os contadores continuam na tabela contadores; o que muda é a chave, que depende do modo:
//
//	loja  (padrão): "<tipo>:<loja>"          cada loja tem a sua sequência
//	unico:          "<tipo>:empresa"         uma sequência para a empresa toda
//	cnpj:           "<tipo>:cnpj:<documento>"  lojas com o mesmo CNPJ dividem a sequência (loja sem CNPJ fica na dela);
//	                                          o documento é o CNPJ sem pontuação, com as letras do alfanumérico (br.Doc)
//
// Cadastros (clientes, fornecedores, transportadoras e funcionários) são sempre da empresa inteira, com a chave de
// sempre ("cliente", "fornecedor"...). O modo dos documentos só troca antes da primeira reserva; por isso não há
// conversão de contadores e a sequência por loja existente nunca muda de lugar.
package numeracao

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
)

type Tipo string

const (
	Cliente        Tipo = "cliente"
	Fornecedor     Tipo = "fornecedor"
	Transportadora Tipo = "transportadora"
	Funcionario    Tipo = "funcionario"
	Orcamento      Tipo = "orcamento"
	Venda          Tipo = "venda"
	Cotacao        Tipo = "cotacao"
	Compra         Tipo = "compra"
	Ajuste         Tipo = "ajuste"
	Transferencia  Tipo = "transferencia"
	Lancamento     Tipo = "lancamento"
)

const (
	ModoLoja  = "loja"
	ModoUnico = "unico"
	ModoCNPJ  = "cnpj"
)

// Registro descreve um tipo de número que a tela e a validação conhecem.
type Registro struct {
	Tipo      Tipo
	Grupo     string
	Nome      string
	Descricao string
	Cadastro  bool // código da empresa inteira, fora do modo
	PermVer   string
	PermEdita string
	// onde ficam os números já usados (maior número existente)
	tabela, colNumero, colLoja string // documentos
	filtroPapel                string // pessoas.papel
}

// Registros, na ordem da tela (a da referência).
var Registros = []Registro{
	{Tipo: Cliente, Grupo: "Cadastros", Nome: "Clientes", Descricao: "Código de cada cliente novo.", Cadastro: true, PermVer: "cadastros.auxiliares.ver", PermEdita: "cadastros.auxiliares.editar", tabela: "pessoas", colNumero: "codigo", filtroPapel: "cliente"},
	{Tipo: Fornecedor, Grupo: "Cadastros", Nome: "Fornecedores", Descricao: "Código de cada fornecedor novo.", Cadastro: true, PermVer: "cadastros.auxiliares.ver", PermEdita: "cadastros.auxiliares.editar", tabela: "pessoas", colNumero: "codigo", filtroPapel: "fornecedor"},
	{Tipo: Transportadora, Grupo: "Cadastros", Nome: "Transportadoras", Descricao: "Código de cada transportadora nova.", Cadastro: true, PermVer: "cadastros.auxiliares.ver", PermEdita: "cadastros.auxiliares.editar", tabela: "pessoas", colNumero: "codigo", filtroPapel: "transportadora"},
	{Tipo: Funcionario, Grupo: "Cadastros", Nome: "Funcionários", Descricao: "Código de cada funcionário novo.", Cadastro: true, PermVer: "cadastros.auxiliares.ver", PermEdita: "cadastros.auxiliares.editar", tabela: "funcionarios", colNumero: "codigo"},
	{Tipo: Orcamento, Grupo: "Vendas", Nome: "Orçamentos", Descricao: "Número de cada orçamento criado.", PermVer: "vendas.auxiliares.ver", PermEdita: "vendas.auxiliares.editar", tabela: "pedidos", colNumero: "numero_orcamento", colLoja: "loja_id"},
	{Tipo: Venda, Grupo: "Vendas", Nome: "Vendas", Descricao: "Número de cada venda criada.", PermVer: "vendas.auxiliares.ver", PermEdita: "vendas.auxiliares.editar", tabela: "pedidos", colNumero: "numero_venda", colLoja: "loja_id"},
	{Tipo: Cotacao, Grupo: "Estoque e compras", Nome: "Cotações", Descricao: "Número de cada cotação a fornecedores.", PermVer: "estoque.auxiliares.ver", PermEdita: "estoque.auxiliares.editar", tabela: "cotacoes", colNumero: "numero", colLoja: "loja_id"},
	{Tipo: Compra, Grupo: "Estoque e compras", Nome: "Compras", Descricao: "Número de cada compra lançada.", PermVer: "estoque.auxiliares.ver", PermEdita: "estoque.auxiliares.editar", tabela: "compras", colNumero: "numero", colLoja: "loja_id"},
	{Tipo: Ajuste, Grupo: "Estoque e compras", Nome: "Ajustes de estoque", Descricao: "Número de cada ajuste manual de estoque.", PermVer: "estoque.auxiliares.ver", PermEdita: "estoque.auxiliares.editar", tabela: "estoque_ajustes", colNumero: "numero", colLoja: "loja_id"},
	{Tipo: Transferencia, Grupo: "Estoque e compras", Nome: "Transferências de estoque", Descricao: "Número de cada transferência entre lojas.", PermVer: "estoque.auxiliares.ver", PermEdita: "estoque.auxiliares.editar", tabela: "transferencias", colNumero: "numero", colLoja: "loja_origem_id"},
	{Tipo: Lancamento, Grupo: "Financeiro", Nome: "Lançamentos financeiros", Descricao: "Código das contas a pagar e a receber.", PermVer: "financeiro.auxiliares.ver", PermEdita: "financeiro.auxiliares.editar", tabela: "lancamentos", colNumero: "numero", colLoja: "loja_id"},
}

func registro(t Tipo) (Registro, bool) {
	for _, r := range Registros {
		if r.Tipo == t {
			return r, true
		}
	}
	return Registro{}, false
}

func mustRegistro(t Tipo) Registro {
	r, ok := registro(t)
	if !ok {
		panic("numeracao: tipo desconhecido " + string(t))
	}
	return r
}

func ModoValido(m string) bool { return m == ModoLoja || m == ModoUnico || m == ModoCNPJ }

// ---------- trava do modo ----------

const sqlTrava = `hashtextextended('numeracao:' || app_tenant()::text, 0)`

// A reserva de número de documento segura a trava compartilhada até o fim da transação; trocar o modo (ou o CNPJ de
// uma loja no modo por CNPJ) pede a exclusiva e espera as reservas em andamento terminarem. Assim ninguém reserva
// com o modo antigo depois da troca. O modo é lido num comando à parte, DEPOIS da trava: em READ COMMITTED cada
// comando enxerga o que já foi confirmado.
func travaCompartilhada(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(`+sqlTrava+`)`)
	return err
}

func travaExclusiva(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(`+sqlTrava+`)`)
	return err
}

func lerModo(ctx context.Context, tx pgx.Tx) (string, error) {
	var m string
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT modo FROM numeracao_config WHERE tenant_id = app_tenant()), 'loja')`).Scan(&m)
	return m, err
}

// resolver devolve a chave do contador e as lojas que dividem essa sequência. Documentos pegam a trava compartilhada
// antes de ler o modo.
func resolver(ctx context.Context, tx pgx.Tx, t Tipo, loja uuid.UUID) (string, []uuid.UUID, error) {
	r := mustRegistro(t)
	if r.Cadastro {
		return string(t), nil, nil
	}
	modo, err := lerModo(ctx, tx)
	if err != nil {
		return "", nil, err
	}
	propria := string(t) + ":" + loja.String()
	switch modo {
	case ModoUnico:
		lojas, err := lojasDe(ctx, tx, `SELECT id FROM lojas`)
		return string(t) + ":empresa", lojas, err
	case ModoCNPJ:
		var cnpj string
		if err := tx.QueryRow(ctx, `SELECT `+db.DocumentoSQL("cnpj")+` FROM lojas WHERE id = $1`, loja).Scan(&cnpj); err != nil && err != pgx.ErrNoRows {
			return "", nil, err
		}
		if cnpj == "" { // loja sem CNPJ não se agrupa por acidente com outra sem CNPJ
			return propria, []uuid.UUID{loja}, nil
		}
		lojas, err := lojasDe(ctx, tx, `SELECT id FROM lojas WHERE `+db.DocumentoSQL("cnpj")+` = $1`, cnpj)
		return string(t) + ":cnpj:" + cnpj, lojas, err
	}
	return propria, []uuid.UUID{loja}, nil
}

func lojasDe(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// ---------- reservas ----------

// Proximo reserva o próximo número de um documento para a loja, no escopo do modo da empresa.
func Proximo(ctx context.Context, tx pgx.Tx, t Tipo, loja uuid.UUID) (int64, error) {
	if err := travaCompartilhada(ctx, tx); err != nil {
		return 0, err
	}
	chave, _, err := resolver(ctx, tx, t, loja)
	if err != nil {
		return 0, err
	}
	return db.NextCodigo(ctx, tx, chave)
}

// ProximoCadastro reserva o próximo código de um cadastro (sempre da empresa inteira).
func ProximoCadastro(ctx context.Context, tx pgx.Tx, t Tipo) (int64, error) {
	return db.NextCodigo(ctx, tx, string(t))
}

// ProximosCadastro reserva n códigos seguidos de um cadastro e devolve o primeiro (gravação em lote).
func ProximosCadastro(ctx context.Context, tx pgx.Tx, t Tipo, n int) (int64, error) {
	return db.NextCodigos(ctx, tx, string(t), n)
}

// ReservarManual valida e consome um número digitado à mão. Trava o contador do escopo ANTES de procurar duplicado,
// para enxergar o documento de uma reserva automática concorrente; no fim o contador avança até o número (nunca
// recua), de modo que a sequência automática não reutiliza um número já tomado. ignorar é o documento que está
// sendo editado (pode manter o próprio número).
func ReservarManual(ctx context.Context, tx pgx.Tx, t Tipo, loja uuid.UUID, numero int64, ignorar uuid.UUID) (int64, error) {
	if err := travaCompartilhada(ctx, tx); err != nil {
		return 0, err
	}
	r := mustRegistro(t)
	chave, lojas, err := resolver(ctx, tx, t, loja)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO contadores (tenant_id, entidade, valor) VALUES (app_tenant(), $1, 0)
		ON CONFLICT (tenant_id, entidade) DO UPDATE SET valor = contadores.valor`, chave); err != nil {
		return 0, err
	}
	var existe bool
	// x:ok sql: r.tabela/colLoja/colNumero vêm do registro fechado de numeração do pacote (const por tipo); valores em $1 a $3
	if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE %s = ANY($1) AND %s = $2 AND id <> $3)`, r.tabela, r.colLoja, r.colNumero),
		lojas, numero, ignorar).Scan(&existe); err != nil {
		return 0, err
	}
	if existe {
		onde := "nesta loja"
		if len(lojas) > 1 {
			onde = "na numeração compartilhada das lojas"
		}
		return 0, apperr.Invalid(map[string]string{"numero": fmt.Sprintf("Já existe %s nº %d %s.", artigo(t), numero, onde)})
	}
	_, err = tx.Exec(ctx, `UPDATE contadores SET valor = greatest(valor, $2) WHERE tenant_id = app_tenant() AND entidade = $1`, chave, numero)
	return numero, err
}

func artigo(t Tipo) string {
	switch t {
	case Orcamento:
		return "o orçamento"
	case Venda:
		return "a venda"
	case Compra:
		return "a compra"
	case Cotacao:
		return "a cotação"
	case Ajuste:
		return "o ajuste"
	case Transferencia:
		return "a transferência"
	}
	return "o lançamento"
}

// ---------- leitura e ajuste do último número ----------

// Ultimo devolve o último número usado (o valor do contador) do tipo no escopo da loja.
func Ultimo(ctx context.Context, tx pgx.Tx, t Tipo, loja uuid.UUID) (int64, error) {
	chave, _, err := resolver(ctx, tx, t, loja)
	if err != nil {
		return 0, err
	}
	var v int64
	err = tx.QueryRow(ctx, `SELECT coalesce((SELECT valor FROM contadores WHERE entidade = $1), 0)`, chave).Scan(&v)
	return v, err
}

// maiorUsado é o maior número que já existe no escopo (documentos) ou na empresa (cadastros).
func maiorUsado(ctx context.Context, tx pgx.Tx, r Registro, lojas []uuid.UUID) (int64, error) {
	var maior int64
	var err error
	switch {
	case r.filtroPapel != "":
		err = tx.QueryRow(ctx, `SELECT coalesce(max(codigo), 0) FROM pessoas WHERE papel = $1`, r.filtroPapel).Scan(&maior)
	case r.Cadastro:
		// x:ok sql: r.tabela/colNumero vêm do registro fechado de numeração do pacote
		err = tx.QueryRow(ctx, fmt.Sprintf(`SELECT coalesce(max(%s), 0) FROM %s`, r.colNumero, r.tabela)).Scan(&maior)
	default:
		// x:ok sql: r.tabela/colNumero/colLoja vêm do registro fechado de numeração do pacote; lojas em $1
		err = tx.QueryRow(ctx, fmt.Sprintf(`SELECT coalesce(max(%s), 0) FROM %s WHERE %s = ANY($1)`, r.colNumero, r.tabela, r.colLoja), lojas).Scan(&maior)
	}
	return maior, err
}

// Definir ajusta o último número usado. Devolve uma mensagem (e não erro) quando o valor é recusado, para o chamador
// montar o erro do campo certo. O contador é travado primeiro (a mesma trava da reserva) e só depois se procura o
// maior número emitido, que então já inclui o de uma criação concorrente. O avanço é registrado na auditoria.
func Definir(ctx context.Context, tx pgx.Tx, t Tipo, loja uuid.UUID, valor int64) (string, error) {
	if !mustRegistro(t).Cadastro {
		if err := travaCompartilhada(ctx, tx); err != nil {
			return "", err
		}
	}
	r := mustRegistro(t)
	chave, lojas, err := resolver(ctx, tx, t, loja)
	if err != nil {
		return "", err
	}
	var atual int64
	if err := tx.QueryRow(ctx, `INSERT INTO contadores (tenant_id, entidade, valor) VALUES (app_tenant(), $1, 0)
		ON CONFLICT (tenant_id, entidade) DO UPDATE SET valor = contadores.valor RETURNING valor`, chave).Scan(&atual); err != nil {
		return "", err
	}
	maior, err := maiorUsado(ctx, tx, r, lojas)
	if err != nil {
		return "", err
	}
	if valor < maior {
		return fmt.Sprintf("Já existe o nº %d; o último número não pode ser menor.", maior), nil
	}
	if valor == atual {
		return "", nil
	}
	if _, err := tx.Exec(ctx, `UPDATE contadores SET valor = $2 WHERE tenant_id = app_tenant() AND entidade = $1`, chave, valor); err != nil {
		return "", err
	}
	p := authctx.Atual(ctx)
	dados := map[string]any{"tipo": string(t), "chave": chave, "de": atual, "para": valor}
	if !r.Cadastro {
		dados["loja_id"] = loja
	}
	return "", audit.Log(ctx, tx, "numeracao", p.TenantID, "ajustada", dados)
}

// ---------- modo ----------

// Estado é o modo atual e se ele ainda pode ser trocado.
type Estado struct {
	Modo    string
	Travado bool
	Motivo  string
}

const motivoTravado = "Já existem documentos numerados. Alterar o modo agora poderia repetir ou pular números; ele só pode ser alterado antes do primeiro número reservado."

// jaHouveReserva diz se algum número de documento já foi reservado (contador acima de zero ou documento existente).
// Documento apagado deixa o contador, então continua contando.
func jaHouveReserva(ctx context.Context, tx pgx.Tx) (bool, error) {
	var usado bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM contadores WHERE valor > 0 AND entidade ~ '^(orcamento|venda|cotacao|compra|ajuste|transferencia|lancamento):')
		OR EXISTS (SELECT 1 FROM pedidos) OR EXISTS (SELECT 1 FROM cotacoes) OR EXISTS (SELECT 1 FROM compras)
		OR EXISTS (SELECT 1 FROM estoque_ajustes) OR EXISTS (SELECT 1 FROM transferencias) OR EXISTS (SELECT 1 FROM lancamentos)`).Scan(&usado)
	return usado, err
}

// Situacao lê o modo e se está travado (sem pegar trava: é só para mostrar).
func Situacao(ctx context.Context, tx pgx.Tx) (Estado, error) {
	m, err := lerModo(ctx, tx)
	if err != nil {
		return Estado{}, err
	}
	usado, err := jaHouveReserva(ctx, tx)
	if err != nil {
		return Estado{}, err
	}
	e := Estado{Modo: m, Travado: usado}
	if usado {
		e.Motivo = motivoTravado
	}
	return e, nil
}

// DefinirModo troca o modo. Só antes da primeira reserva de documentos: depois, recusa com o motivo.
func DefinirModo(ctx context.Context, tx pgx.Tx, modo string) error {
	if !ModoValido(modo) {
		return apperr.Invalid(map[string]string{"modo": "Escolha uma sequência só, por loja ou por CNPJ."})
	}
	if err := travaExclusiva(ctx, tx); err != nil {
		return err
	}
	atual, err := lerModo(ctx, tx)
	if err != nil {
		return err
	}
	if atual == modo {
		return nil
	}
	usado, err := jaHouveReserva(ctx, tx)
	if err != nil {
		return err
	}
	if usado {
		return apperr.Conflict(motivoTravado)
	}
	p := authctx.Atual(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO numeracao_config (tenant_id, modo, atualizado_em, atualizado_por) VALUES (app_tenant(), $1, clock_timestamp(), $2)
		ON CONFLICT (tenant_id) DO UPDATE SET modo = EXCLUDED.modo, atualizado_em = greatest(clock_timestamp(), numeracao_config.atualizado_em + interval '1 microsecond'), atualizado_por = EXCLUDED.atualizado_por`, modo, num.UUIDOuNil(p.AtorID())); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "numeracao", p.TenantID, "modo_alterado", map[string]any{"de": atual, "para": modo})
}

// chaveCNPJ é a chave do contador de um tipo para um CNPJ já normalizado (br.Doc); sem CNPJ a loja fica na sequência própria.
func chaveCNPJ(t Tipo, cnpj string, loja uuid.UUID) string {
	if cnpj == "" {
		return string(t) + ":" + loja.String()
	}
	return string(t) + ":cnpj:" + cnpj
}

// outrasLojas conta as outras lojas da empresa com esse CNPJ (0 se o CNPJ é vazio: loja sem CNPJ não se agrupa).
func outrasLojas(ctx context.Context, tx pgx.Tx, cnpj string, loja uuid.UUID) (int, error) {
	if cnpj == "" {
		return 0, nil
	}
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM lojas WHERE id <> $1 AND `+db.DocumentoSQL("cnpj")+` = $2`, loja, cnpj).Scan(&n)
	return n, err
}

// lojaTemDocumentos diz se a loja já emitiu algum documento numerado.
func lojaTemDocumentos(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (bool, error) {
	vistos := map[string]bool{}
	for _, r := range Registros {
		if r.Cadastro || vistos[r.tabela+r.colLoja] {
			continue
		}
		vistos[r.tabela+r.colLoja] = true
		var tem bool
		// x:ok sql: r.tabela/colLoja vêm do registro fechado de numeração do pacote; loja em $1
		if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE %s = $1)`, r.tabela, r.colLoja), loja).Scan(&tem); err != nil || tem {
			return tem, err
		}
	}
	return false, nil
}

// ValidarCNPJLoja decide se o CNPJ de uma loja pode mudar. Fora do modo por CNPJ ele não define a sequência: livre.
// No modo por CNPJ, mudar o CNPJ move a loja de grupo, e isso só vale sem risco de repetir número:
//   - a loja não tem número no escopo atual (sem documentos e, se está sozinha, contadores zerados): livre;
//   - a loja está sozinha no grupo de origem e no de destino: os contadores dela são levados para a chave nova
//     (nunca recuam), na mesma transação;
//   - senão (entraria ou sairia de um grupo com outras lojas já numeradas): recusa.
//
// O modo é lido antes, sem trava; a trava exclusiva (que espera as reservas em andamento) só é tomada no modo por CNPJ,
// e o modo é lido de novo depois dela.
func ValidarCNPJLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID, novo string) error {
	var atual string
	if err := tx.QueryRow(ctx, `SELECT `+db.DocumentoSQL("cnpj")+` FROM lojas WHERE id = $1`, loja).Scan(&atual); err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	doc := br.Doc(novo)
	if doc == atual {
		return nil
	}
	// Lê o modo só como palpite para escolher a trava; o valor que vale é o lido depois dela. Fora do modo por CNPJ
	// basta a trava compartilhada (o save fiscal espera uma troca de modo em andamento); no modo por CNPJ vai direto à exclusiva.
	palpite, err := lerModo(ctx, tx)
	if err != nil {
		return err
	}
	if palpite == ModoCNPJ {
		err = travaExclusiva(ctx, tx)
	} else {
		err = travaCompartilhada(ctx, tx)
	}
	if err != nil {
		return err
	}
	modo, err := lerModo(ctx, tx)
	if err != nil || modo != ModoCNPJ {
		return err
	}
	if palpite != ModoCNPJ { // o modo mudou entre o palpite e a trava
		if err := travaExclusiva(ctx, tx); err != nil {
			return err
		}
	}
	docs, err := lojaTemDocumentos(ctx, tx, loja)
	if err != nil {
		return err
	}
	var proprios int64 // maior contador das chaves da origem
	for _, r := range Registros {
		if r.Cadastro {
			continue
		}
		var v int64
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT valor FROM contadores WHERE entidade = $1), 0)`, chaveCNPJ(r.Tipo, atual, loja)).Scan(&v); err != nil {
			return err
		}
		proprios = max(proprios, v)
	}
	ori, err := outrasLojas(ctx, tx, atual, loja)
	if err != nil {
		return err
	}
	// sem documentos, a loja só sai livre se não tem sequência própria para levar (zerada) ou se a sequência é de um grupo
	if !docs && (ori > 0 || proprios == 0) {
		return nil
	}
	dest, err := outrasLojas(ctx, tx, doc, loja)
	if err != nil {
		return err
	}
	if ori > 0 || dest > 0 {
		return apperr.Invalid(map[string]string{"cnpj": "A numeração está dividida por CNPJ e esta loja já tem documentos; alterar o CNPJ a levaria para uma sequência compartilhada com outras lojas e poderia repetir números."})
	}
	p := authctx.Atual(ctx)
	for _, r := range Registros {
		if r.Cadastro {
			continue
		}
		de, para := chaveCNPJ(r.Tipo, atual, loja), chaveCNPJ(r.Tipo, doc, loja)
		if de == para {
			continue
		}
		var origem, destino int64
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT valor FROM contadores WHERE entidade = $1), 0), coalesce((SELECT valor FROM contadores WHERE entidade = $2), 0)`, de, para).Scan(&origem, &destino); err != nil {
			return err
		}
		if origem == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO contadores (tenant_id, entidade, valor) VALUES (app_tenant(), $1, $2)
			ON CONFLICT (tenant_id, entidade) DO UPDATE SET valor = greatest(contadores.valor, EXCLUDED.valor)`, para, origem); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "numeracao", p.TenantID, "movida_cnpj",
			map[string]any{"tipo": string(r.Tipo), "de": de, "para": para, "valor_origem": origem, "valor_destino": destino, "loja_id": loja}); err != nil {
			return err
		}
	}
	return nil
}

// Ordenados devolve os tipos na ordem em que os fluxos reais travam os contadores (a de Registros: cadastros, venda,
// compra... e lançamento por último, pois a venda e a compra reservam o lançamento depois do próprio número). Quem
// trava em outra ordem pode se enroscar com uma venda ou compra em andamento.
func Ordenados(ts []Tipo) []Tipo {
	pos := func(t Tipo) int {
		for i, r := range Registros {
			if r.Tipo == t {
				return i
			}
		}
		return len(Registros)
	}
	out := append([]Tipo(nil), ts...)
	sort.SliceStable(out, func(i, j int) bool { return pos(out[i]) < pos(out[j]) })
	return out
}
