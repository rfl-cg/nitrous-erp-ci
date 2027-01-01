package marketing

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/tags"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/relatorios"
	"nitrous/api/internal/vendas"
)

// selecaoCandidatosSQL é a base de todo público de e-mail: o cliente ativo com o consentimento e o bloqueio já resolvidos. As condições do
// público (consultaCandidatos) e as jornadas por gatilho (jornadas_rotina.go) acrescentam o próprio filtro depois do WHERE.
const selecaoCandidatosSQL = `SELECT c.id,c.nome,coalesce(c.email,'') AS email,c.promo_email_consentimento AS consentiu,
		EXISTS(SELECT 1 FROM mk_bloqueios b WHERE b.email_normalizado=lower(btrim(c.email))) AS bloqueado
		FROM pessoas c WHERE c.papel='cliente' AND c.ativo AND c.deleted_at IS NULL`

func candidatosComLojas(ctx context.Context, tx pgx.Tx, in CondicoesPublicoMarketing, lojas []uuid.UUID, restrito bool) ([]CandidatoPublicoMarketing, error) {
	q, args := consultaCandidatos(in, lojas, restrito)
	rows, err := tx.Query(ctx, q+" ORDER BY lower(c.nome),c.id", args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (c CandidatoPublicoMarketing, err error) {
		err = row.Scan(&c.ID, &c.Nome, &c.Email, &c.consentiu, &c.bloqueado)
		return
	})
}

func consultaCandidatos(in CondicoesPublicoMarketing, lojas []uuid.UUID, restrito bool) (string, []any) {
	cd := db.NovasCondicoes()
	arg := cd.Param
	var data string
	hoje := func() string {
		if data == "" {
			data = "(" + arg(br.Hoje()) + "::text)::date"
		}
		return data
	}
	venda := "p.cliente_id=c.id AND p.deleted_at IS NULL AND " + vendas.CondicaoEtapaVendaSQL
	if restrito && slices.ContainsFunc(in.Condicoes, func(c CondicaoPublicoMarketing) bool {
		return c.Tipo == "inativos" || c.Tipo == "produto" || c.Tipo == "grupo" || c.Tipo == "tag_produto" || c.Tipo == "loja" || c.Tipo == "lote"
	}) {
		venda += " AND p.loja_id=ANY(" + arg(lojas) + "::uuid[])"
	}
	condicoes := make([]string, 0, len(in.Condicoes))
	for _, c := range in.Condicoes {
		switch c.Tipo {
		case "inativos":
			condicoes = append(condicoes, relatorios.CondicaoPublicoInativoSQL(venda+" AND p.data_venda <= "+hoje(), arg(c.Dias), hoje()))
		case "produto", "grupo", "tag_produto":
			referencia := "pi.item_id"
			switch c.Tipo {
			case "grupo":
				referencia = "i.grupo_id"
			case "tag_produto": // a variação herda as tags do produto pai
				referencia = ""
			}
			// só um parâmetro por condição: um $n reservado e não usado faz o Postgres recusar a consulta (42P18)
			var filtroRef string
			if referencia == "" {
				filtroRef = tags.Item.Existe("coalesce(i.pai_id,i.id)", arg(*c.ID))
			} else {
				filtroRef = referencia + "=" + arg(*c.ID)
			}
			condicoes = append(condicoes, `EXISTS(SELECT 1 FROM pedidos p
				JOIN situacoes_pedido s ON s.id=p.situacao_venda_id AND s.lanca_financeiro
				JOIN pedido_itens pi ON pi.pedido_id=p.id AND pi.tipo='produto'
				JOIN itens i ON i.id=pi.item_id WHERE `+venda+
				" AND "+filtroRef+" AND p.data_venda BETWEEN "+hoje()+"-make_interval(months=>"+arg(c.Meses)+"::int) AND "+hoje()+")")
		case "lote": // LOT-02: quem ainda está com o lote (recall), pela mesma conta do rastreio; só prepara o público salvo, não envia nada
			condicoes = append(condicoes, `EXISTS(SELECT 1 FROM pedidos p JOIN (`+movimento.LiquidoLotePorPedidoSQL(arg(*c.ID)+"::uuid")+`) l ON l.pedido_id=p.id
				WHERE `+venda+` AND l.comprou-l.devolveu>0)`)
		case "aniversario":
			condicoes = append(condicoes, "extract(month from c.data_nascimento)=coalesce(nullif("+arg(c.Mes)+"::int,0),extract(month from "+hoje()+")::int)")
		case "cidade":
			cidade := arg(strings.TrimSpace(c.Cidade))
			uf := arg(strings.ToUpper(strings.TrimSpace(c.UF)))
			condicoes = append(condicoes, `EXISTS(SELECT 1 FROM pessoa_enderecos e WHERE e.pessoa_id=c.id AND e.principal
				AND (`+cidade+"='' OR lower(e.cidade)=lower("+cidade+")) AND ("+uf+"='' OR e.uf="+uf+"))")
		case "etiqueta":
			condicoes = append(condicoes, tags.Cliente.Existe("c.id", arg(*c.ID)))
		case "loja":
			condicoes = append(condicoes, `(SELECT p.loja_id FROM pedidos p
				JOIN situacoes_pedido s ON s.id=p.situacao_venda_id AND s.lanca_financeiro WHERE `+venda+
				" AND p.data_venda <= "+hoje()+" ORDER BY p.data_venda DESC,p.id DESC LIMIT 1)="+arg(*c.ID))
		}
	}
	q := selecaoCandidatosSQL
	if len(condicoes) > 0 {
		juncao := " AND "
		if in.Combinar == "ou" {
			juncao = " OR "
		}
		q += " AND (" + strings.Join(condicoes, juncao) + ")"
	}
	return q, cd.Args
}

func (s *Service) contarCandidatos(ctx context.Context, tx pgx.Tx, in CondicoesPublicoMarketing, out *ContagemPublicoMarketing) error {
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return err
	}
	q, args := consultaCandidatos(in, lojas, restrito)
	// texto.EmailValido é a regra de validade dos envios. Valide uma vez por endereço,
	// sem carregar as fichas, e deixe o SQL agregar e paginar os destinatários.
	rows, err := tx.Query(ctx, "SELECT DISTINCT email FROM ("+q+") candidatos WHERE email<>''", args...)
	if err != nil {
		return err
	}
	enderecos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	brutos, validos, consultar := []string{}, []string{}, []string{}
	vistos := make(map[string]bool)
	for _, bruto := range enderecos {
		email := texto.NormalizarEmail(bruto)
		if !texto.EmailValido(email) {
			continue
		}
		brutos = append(brutos, bruto)
		validos = append(validos, email)
		if !vistos[email] {
			consultar = append(consultar, email)
			vistos[email] = true
		}
	}
	suprimidos, err := s.supressao.SupressoesMarketing(ctx, consultar)
	if err != nil {
		return err
	}
	bloqueados := make([]string, 0, len(suprimidos))
	for email, bloqueado := range suprimidos {
		if bloqueado {
			bloqueados = append(bloqueados, email)
		}
	}
	cd := db.NovasCondicoes().ComArgs(args...)
	pBrutos, pValidos, pBloqueados := cd.Param(brutos), cd.Param(validos), cd.Param(bloqueados)
	limite, argsJ := db.Janela{Page: out.Amostra.Page, Per: out.Amostra.PerPage}.SQLParam(cd.Proximo())
	args = append(cd.Args, argsJ...)
	query := fmt.Sprintf(`WITH candidatos AS (%s), enderecos AS (
		SELECT c.*, v.normalizado, c.bloqueado OR v.normalizado=ANY(%[4]s::text[]) AS excluido
		FROM candidatos c LEFT JOIN unnest(%[2]s::text[], %[3]s::text[]) v(bruto,normalizado) ON v.bruto=c.email
	), elegiveis AS (
		SELECT DISTINCT ON (normalizado) id,nome,normalizado AS email
		FROM enderecos WHERE normalizado IS NOT NULL AND consentiu AND NOT excluido
		ORDER BY normalizado, lower(nome), id
	), contagem AS (
		SELECT count(*) AS atendem, count(normalizado) AS com_email,
			count(normalizado) FILTER (WHERE consentiu) AS com_consentimento,
			count(normalizado) FILTER (WHERE consentiu AND excluido) AS bloqueados,
			(SELECT count(*) FROM elegiveis) AS total
		FROM enderecos
	), amostra AS (
		SELECT * FROM elegiveis ORDER BY lower(nome),id%[5]s
	)
	SELECT atendem,com_email,com_consentimento,bloqueados,total,
		coalesce((SELECT jsonb_agg(amostra ORDER BY lower(nome),id) FROM amostra),'[]'::jsonb)
	FROM contagem`, q, pBrutos, pValidos, pBloqueados, limite)
	// x:ok sql: query só interpola q (condições do filtro, com arg() $n), os $n de db.Condicoes.Param e limite por inteiro
	if err := tx.QueryRow(ctx, query, args...).Scan(&out.Atendem, &out.ComEmail, &out.ComConsentimento,
		&out.Bloqueados, &out.Amostra.Total, &out.Amostra.Items); err != nil {
		return err
	}
	out.ForaDoBloqueio = out.Amostra.Total
	out.Duplicados = out.ComConsentimento - out.Bloqueados - out.ForaDoBloqueio
	return nil
}
