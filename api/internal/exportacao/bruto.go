package exportacao

import (
	"archive/zip"
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/segredo"
)

// Dados brutos: o que garante que NENHUMA tabela da empresa fica de fora. Além dos arquivos escolhidos (cadastros, pedidos, financeiro…), toda
// tabela com tenant_id sai em dados-brutos/<tabela>.csv, tal como está no banco, a menos que esteja em TabelasExcluidas, com o motivo.
// A lista de tabelas vem do catálogo do banco na hora da exportação: tabela nova entra sozinha, e a guarda (api/internal/app) falha se
// uma exclusão apontar para tabela que não existe mais ou se uma coluna de nome suspeito sair sem revisão.
//
// Segredos: uma coluna não sai se o nome indica segredo (segredo.Sensivel: senha, token, hash, valor cifrado…), se é o índice de busca ou se está
// em ColunasOmitidas. Coluna binária de nome inocente (foto, assinatura, XML) sai como arquivo em dados-brutos/arquivos/. ColunasLiberadas é a lista revisada dos nomes que só parecem segredo («cartao_id», «tokens_entrada»).

// prazoLeitura é o prazo de cada transação de leitura: uma tabela grande não cabe nos 60 s padrão do banco (ROB-23).
const prazoLeitura = 30 * time.Minute

// TabelasExcluidas são as tabelas da empresa que NÃO saem em dados-brutos/ (tabela → motivo). Só entram aqui o que guarda segredo ou sessão e o
// que é cache ou estado transitório derivado de outro dado. Dado de negócio nunca é excluído.
var TabelasExcluidas = map[string]string{
	// segredos, credenciais e sessões
	"refresh_tokens":            "sessões abertas: o token de renovação é segredo",
	"api_keys":                  "chaves de API: só existe o resumo (hash) da chave, que é segredo",
	"oauth_codigos":             "autorizações de aplicativos (OAuth/MCP): códigos e tokens são segredo",
	"oauth_tokens":              "autorizações de aplicativos (OAuth/MCP): códigos e tokens são segredo",
	"oauth_concessoes":          "autorizações de aplicativos (OAuth/MCP): vinculadas aos tokens, que são segredo",
	"codigos_verificacao":       "códigos de verificação de vida curta: segredo",
	"email_codigos":             "códigos de verificação de vida curta: segredo",
	"senha_redefinicoes":        "pedidos de troca de senha: o token é segredo",
	"codigos_envios":            "registro dos códigos de verificação enviados (resumo do número): segredo de segurança",
	"telegram_codigos":          "códigos de vínculo do Telegram: segredo",
	"usuario_2fa_codigos":       "códigos de recuperação da verificação em duas etapas: segredo",
	"usuario_2fa":               "segredo da verificação em duas etapas",
	"usuario_2fa_estado":        "controle de tentativas da verificação em duas etapas: estado de segurança, sem dado de negócio",
	"usuario_2fa_falhas":        "controle de tentativas da verificação em duas etapas: estado de segurança, sem dado de negócio",
	"seguranca_dispositivos":    "impressão digital dos aparelhos conhecidos: controle de segurança",
	"sessoes_aparelhos":         "hash do identificador dos aparelhos das sessões: controle de segurança",
	"acesso_log":                "trilha de acesso (PERM-27): livro de auditoria encadeado por hash e só de inserção; não é dado de negócio e não volta por importação",
	"acesso_log_cabeca":         "último elo da cadeia da trilha de acesso (PERM-27): controle de integridade",
	"acesso_log_ancoras":        "âncoras diárias da trilha de acesso (PERM-27): controle de integridade",
	"push_assinaturas":          "chaves da notificação push do navegador (auth e p256dh): segredo",
	"agenda_ical_tokens":        "links da agenda por token: segredo",
	"cliente_portal_links":      "links do portal do cliente por token: segredo",
	"links_publicos":            "links públicos dos documentos por token: segredo",
	"integracoes_credenciais":   "credenciais das integrações, cifradas: segredo",
	"mkt_credenciais":           "credenciais dos canais de venda, cifradas: segredo",
	"fiscal_certificados":       "certificado digital e senha, cifrados: segredo",
	"banco_api_conexoes":        "credenciais e certificado dos bancos por API, cifrados: segredo",
	"telegram_bots":             "segredo do webhook do bot do Telegram",
	"integracoes_oauth_estados": "estado temporário do login OAuth: segredo e transitório",
	"mkt_oauth_estados":         "estado temporário do login OAuth: segredo e transitório",
	"exportacoes_empresa":       "controle desta própria exportação (link de uso único e arquivo armazenado)",
	// cache e estado transitório, derivados de outro dado
	"chaves_idempotencia":       "cache das respostas de pedidos repetidos (vale poucos dias): derivado",
	"geocodificacoes":           "cache das consultas de endereço ao provedor de mapas: derivado, sem dado da empresa",
	"arquivos_remocao_pendente": "fila técnica da limpeza de arquivos: transitória",
	"ia_gastos_totais":          "totais por dia do gasto de IA: derivados de ia_gastos, que sai inteira",
	"evento_entregas":           "controle da entrega dos eventos aos consumidores internos: derivado dos eventos",
	"evento_marcas":             "marcas de deduplicação de vida curta: derivadas",
	"whatsapp_turnos":           "estado transitório da conversa do atendente: derivado",
	"ia_pedidos_vivos":          "rascunho transitório de pedido do assistente: derivado",
	"webhook_entregas":          "tentativas de entrega dos webhooks (corpo e resposta): log técnico, derivado dos eventos",
	"itens_som":                 "índice da busca por som: derivado do nome do produto ou serviço",
	"pessoas_som":               "índice da busca por som: derivado do nome do cliente ou fornecedor",
}

// ColunasLiberadas são colunas cujo nome parece segredo mas não é (tabela → coluna → motivo da revisão).
var ColunasLiberadas = map[string]map[string]string{
	"cartao_faturas":  {"cartao_id": "identificador do cartão (chave estrangeira), não o número"},
	"cartao_itens":    {"cartao_id": "identificador do cartão (chave estrangeira), não o número"},
	"ia_gastos":       {"tokens_cache": "contador de tokens de IA consumidos", "tokens_entrada": "contador de tokens de IA consumidos", "tokens_saida": "contador de tokens de IA consumidos"},
	"monitor_envios":  {"tokens_entrada": "contador de tokens de IA consumidos", "tokens_saida": "contador de tokens de IA consumidos"},
	"msg_ia_decisoes": {"tokens_entrada": "contador de tokens de IA consumidos", "tokens_saida": "contador de tokens de IA consumidos"},
	"grupos_acesso":   {"exige_2fa": "indicador de que o grupo exige a verificação em duas etapas"},
	"usuario_celular": {"codigo_2fa_em": "data do último código enviado, não o código"},
}

// ColunasOmitidas são colunas que o nome não denuncia mas que podem guardar segredo (tabela → coluna → motivo).
var ColunasOmitidas = map[string]map[string]string{
	"webhooks":             {"url": "o endereço de destino pode trazer um token na própria URL"},
	"integracoes_conexoes": {"config": "configuração do provedor: pode trazer credenciais"},
	"mkt_contas":           {"config": "configuração do canal: pode trazer credenciais"},
}

// tiposOmitidos são os tipos de coluna que não saem (tipo → motivo).
var tiposOmitidos = map[string]string{
	"tsvector": "índice de busca, derivado das outras colunas",
}

// motivoSemID é a omissão de uma coluna binária numa tabela sem a coluna id: o arquivo não teria nome para ligar à linha.
const motivoSemID = "conteúdo binário numa tabela sem coluna id: não há nome para vincular o arquivo à linha"

// MotivoOmissao diz por que a coluna não sai em dados-brutos/ (vazio = sai).
func MotivoOmissao(tabela, coluna, tipo string) string {
	if m := ColunasOmitidas[tabela][coluna]; m != "" {
		return m
	}
	if m := tiposOmitidos[tipo]; m != "" {
		return m
	}
	if _, ok := ColunasLiberadas[tabela][coluna]; ok {
		return ""
	}
	if segredo.Sensivel(coluna) {
		return "o nome da coluna indica segredo ou chave (senha, token, hash, chave…)"
	}
	return ""
}

// CatalogoSQL lista as colunas de toda tabela da empresa (com tenant_id), na ordem do banco. Partições filhas não entram (a tabela mãe já as lê).
const CatalogoSQL = `SELECT c.relname, a.attname, format_type(a.atttypid, a.atttypmod)
	FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
	WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p') AND NOT c.relispartition
	  AND EXISTS (SELECT 1 FROM pg_attribute t WHERE t.attrelid = c.oid AND t.attname = 'tenant_id' AND NOT t.attisdropped)
	ORDER BY c.relname, a.attnum`

// LinhaCatalogo é uma linha do CatalogoSQL.
type LinhaCatalogo struct{ Tabela, Coluna, Tipo string }

// ColunaBruta é uma coluna que sai.
type ColunaBruta struct {
	Nome, Tipo string
	Binaria    bool // bytea: o CSV traz o caminho do arquivo em dados-brutos/arquivos/, e o conteúdo vai para lá
}

// ColunaOmitida é uma coluna que não sai, com o motivo.
type ColunaOmitida struct{ Coluna, Motivo string }

// TabelaBruta é uma tabela que sai em dados-brutos/<tabela>.csv.
type TabelaBruta struct {
	Nome     string
	Colunas  []ColunaBruta
	Omitidas []ColunaOmitida
	Apagavel bool // tem deleted_at: só saem os registros não apagados
}

// Plano é o que o catálogo do banco resulta: as tabelas que saem e as excluídas (com o motivo).
type Plano struct {
	Exportadas []TabelaBruta
	Excluidas  map[string]string
}

// PlanejarBrutas monta o plano a partir do catálogo: toda tabela sai, menos as de TabelasExcluidas; em cada uma, só as colunas sem omissão.
func PlanejarBrutas(linhas []LinhaCatalogo) Plano {
	p := Plano{Excluidas: map[string]string{}}
	var atual *TabelaBruta
	temID := false
	fechar := func() {
		if atual != nil {
			if !temID { // sem id não há nome de arquivo: a coluna binária fica de fora, com o motivo
				cols := atual.Colunas[:0:0]
				for _, c := range atual.Colunas {
					if c.Binaria {
						atual.Omitidas = append(atual.Omitidas, ColunaOmitida{c.Nome, motivoSemID})
						continue
					}
					cols = append(cols, c)
				}
				atual.Colunas = cols
			}
			p.Exportadas = append(p.Exportadas, *atual)
			atual, temID = nil, false
		}
	}
	for _, l := range linhas {
		if m, ok := TabelasExcluidas[l.Tabela]; ok {
			fechar()
			p.Excluidas[l.Tabela] = m
			continue
		}
		if atual == nil || atual.Nome != l.Tabela {
			fechar()
			atual = &TabelaBruta{Nome: l.Tabela}
		}
		if l.Coluna == "deleted_at" {
			atual.Apagavel = true
		}
		if l.Coluna == "id" {
			temID = true
		}
		if m := MotivoOmissao(l.Tabela, l.Coluna, l.Tipo); m != "" {
			atual.Omitidas = append(atual.Omitidas, ColunaOmitida{l.Coluna, m})
			continue
		}
		atual.Colunas = append(atual.Colunas, ColunaBruta{l.Coluna, l.Tipo, l.Tipo == "bytea"})
	}
	fechar()
	return p
}

func (t TabelaBruta) cabecalho() []string {
	h := make([]string, len(t.Colunas))
	for i, c := range t.Colunas {
		h[i] = c.Nome
	}
	return h
}

// sql lê a tabela inteira (só os registros não apagados, se ela os apaga com deleted_at). Toda coluna sai como texto do banco: o vazio é nulo.
func (t TabelaBruta) sql() string {
	exprs := make([]string, len(t.Colunas))
	for i, c := range t.Colunas {
		col := pgx.Identifier{c.Nome}.Sanitize()
		exprs[i] = "coalesce(" + col + "::text, '')"
		if c.Binaria {
			exprs[i] = "CASE WHEN " + col + " IS NULL THEN '' ELSE '" + caminhoArquivo(t.Nome, c.Nome, "' || id::text || '") + "' END"
		}
	}
	q := "SELECT " + strings.Join(exprs, ", ") + " FROM " + pgx.Identifier{t.Nome}.Sanitize()
	if t.Apagavel {
		q += " WHERE deleted_at IS NULL"
	}
	return q
}

// caminhoArquivo é o caminho, dentro de dados-brutos/, do arquivo da coluna binária de uma linha (id entre os pedaços).
func caminhoArquivo(tabela, coluna, id string) string {
	return "arquivos/" + tabela + "/" + id + "." + coluna
}

// binarias são as colunas que viram arquivo.
func (t TabelaBruta) binarias() []string {
	var out []string
	for _, c := range t.Colunas {
		if c.Binaria {
			out = append(out, c.Nome)
		}
	}
	return out
}

// tipoLegivel descreve o tipo do banco para o LEIAME.
func tipoLegivel(tipo string) string {
	switch {
	case tipo == "uuid":
		return "identificador (UUID)"
	case tipo == "text", strings.HasPrefix(tipo, "character"):
		return "texto"
	case tipo == "integer", tipo == "bigint", tipo == "smallint":
		return "número inteiro"
	case strings.HasPrefix(tipo, "numeric"), tipo == "double precision", tipo == "real":
		return "número (ponto como separador decimal)"
	case tipo == "boolean":
		return "true ou false"
	case strings.HasPrefix(tipo, "timestamp with"):
		return "data e hora com fuso (AAAA-MM-DD hh:mm:ss+00)"
	case strings.HasPrefix(tipo, "timestamp"):
		return "data e hora (AAAA-MM-DD hh:mm:ss)"
	case tipo == "date":
		return "data (AAAA-MM-DD)"
	case tipo == "jsonb", tipo == "json":
		return "JSON"
	case tipo == "bytea":
		return "arquivo (o texto é o caminho dentro de dados-brutos/; o conteúdo está lá)"
	case strings.HasSuffix(tipo, "[]"):
		return "lista ({a,b,c})"
	}
	return tipo
}

// catalogo lê o catálogo do banco (não depende da empresa: só a estrutura).
func (s *Service) catalogo(ctx context.Context) ([]LinhaCatalogo, error) {
	var out []LinhaCatalogo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, CatalogoSQL)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l LinhaCatalogo
			if err := rows.Scan(&l.Tabela, &l.Coluna, &l.Tipo); err != nil {
				return err
			}
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, err
}

// escreverBruta grava dados-brutos/<tabela>.csv lendo do banco em fluxo, sob RLS (só a empresa de quem pediu). A tabela sem registros não vira
// arquivo: o índice diz que ela está vazia. O cabeçalho e o arquivo só abrem na primeira linha.
func (s *Service) escreverBruta(ctx context.Context, zw *zip.Writer, t TabelaBruta) (arquivoGravado, error) {
	caminho := "dados-brutos/" + t.Nome + ".csv"
	out := arquivoGravado{caminho: caminho, desc: "Tabela «" + t.Nome + "» como está no banco de dados (identificadores, datas e números no formato do banco).", descCol: map[string]string{}}
	for _, c := range t.Colunas {
		out.colunas = append(out.colunas, c.Nome)
		out.descCol[c.Nome] = "Coluna do tipo " + tipoLegivel(c.Tipo) + "."
	}
	var csv *planilha.CSV
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := db.Prazo(ctx, tx, prazoLeitura, prazoLeitura); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, t.sql())
		if err != nil {
			return fmt.Errorf("ler %s: %w", t.Nome, err)
		}
		defer rows.Close()
		for rows.Next() {
			vals := make([]string, len(t.Colunas))
			ptrs := make([]any, len(vals))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return err
			}
			if csv == nil {
				w, err := s.novoArquivo(zw, caminho)
				if err != nil {
					return err
				}
				csv = planilha.NovoCSV(w)
				if err := csv.Linha(out.colunas); err != nil {
					return err
				}
			}
			if err := csv.Linha(vals); err != nil {
				return err
			}
			out.linhas++
		}
		return rows.Err()
	})
	if err != nil {
		return out, err
	}
	if csv != nil {
		err = csv.Fechar()
	}
	if err != nil {
		return out, err
	}
	for _, col := range t.binarias() {
		if out.linhas == 0 {
			break
		}
		if err := s.escreverBinarias(ctx, zw, t, col); err != nil {
			return out, err
		}
	}
	return out, nil
}

// escreverBinarias grava no ZIP o conteúdo de uma coluna binária, um arquivo por linha (dados-brutos/arquivos/<tabela>/<id>.<coluna>), sem recomprimir
// (fotos, assinaturas e XML pequenos); o CSV da tabela traz o caminho de cada um.
func (s *Service) escreverBinarias(ctx context.Context, zw *zip.Writer, t TabelaBruta, col string) error {
	q := "SELECT id::text, " + pgx.Identifier{col}.Sanitize() + " FROM " + pgx.Identifier{t.Nome}.Sanitize() + " WHERE " + pgx.Identifier{col}.Sanitize() + " IS NOT NULL"
	if t.Apagavel {
		q += " AND deleted_at IS NULL"
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := db.Prazo(ctx, tx, prazoLeitura, prazoLeitura); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, q)
		if err != nil {
			return fmt.Errorf("ler %s.%s: %w", t.Nome, col, err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var dados []byte
			if err := rows.Scan(&id, &dados); err != nil {
				return err
			}
			w, err := s.novoArquivoComo(zw, "dados-brutos/"+caminhoArquivo(t.Nome, col, id), zip.Store)
			if err != nil {
				return err
			}
			if _, err := w.Write(dados); err != nil {
				return err
			}
		}
		return rows.Err()
	})
}

// exportarBrutas grava os dados-brutos/ de todas as tabelas do plano e os dois índices (tabelas e colunas que não saem). registrar conta o
// progresso a cada arquivo gravado.
func (s *Service) exportarBrutas(ctx context.Context, zw *zip.Writer, registrar func(arquivoGravado)) error {
	linhas, err := s.catalogo(ctx)
	if err != nil {
		return err
	}
	plano := PlanejarBrutas(linhas)
	indice := [][]string{}
	omitidas := [][]string{}
	for _, t := range plano.Exportadas {
		a, err := s.escreverBruta(ctx, zw, t)
		if err != nil {
			return err
		}
		situacao := "exportada"
		if a.linhas == 0 {
			situacao = "sem registros"
		} else {
			registrar(a)
		}
		indice = append(indice, []string{t.Nome, situacao, fmt.Sprint(a.linhas), ""})
		for _, o := range t.Omitidas {
			omitidas = append(omitidas, []string{t.Nome, o.Coluna, o.Motivo})
		}
	}
	for t, m := range plano.Excluidas {
		indice = append(indice, []string{t, "não exportada", "", m})
	}
	sort.Slice(indice, func(i, j int) bool { return indice[i][0] < indice[j][0] })
	sort.Slice(omitidas, func(i, j int) bool {
		if omitidas[i][0] != omitidas[j][0] {
			return omitidas[i][0] < omitidas[j][0]
		}
		return omitidas[i][1] < omitidas[j][1]
	})
	for _, f := range []struct {
		caminho, desc string
		cab           []string
		linhas        [][]string
		descCol       map[string]string
	}{
		{"dados-brutos/indice-tabelas.csv", "Todas as tabelas de dados da empresa: se saíram nesta pasta, se estão sem registros ou por que não saem (segredos, sessões e caches nunca saem).", []string{"Tabela", "Situação", "Linhas", "Motivo"}, indice,
			map[string]string{"Tabela": "Nome da tabela no banco (o arquivo é dados-brutos/<tabela>.csv).", "Situação": "exportada, sem registros (não gera arquivo) ou não exportada.", "Linhas": "Registros gravados no arquivo.", "Motivo": "Por que a tabela não sai (só nas não exportadas)."}},
		{"dados-brutos/colunas-omitidas.csv", "Colunas que não saem, mesmo em tabelas exportadas: segredos (senhas, chaves, tokens, resumos, valores cifrados) e índices de busca.", []string{"Tabela", "Coluna", "Motivo"}, omitidas,
			map[string]string{"Tabela": "Tabela da coluna.", "Coluna": "Nome da coluna não incluída.", "Motivo": "Por que a coluna não sai."}},
	} {
		b, err := planilha.ToCSV(f.cab, f.linhas)
		if err != nil {
			return err
		}
		a, err := s.copiarCSV(zw, f.caminho, f.desc, b, f.descCol)
		if err != nil {
			return err
		}
		registrar(a)
	}
	return nil
}
