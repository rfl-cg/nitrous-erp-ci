package assistente

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/texto"
)

// IA-V2-06: respostas com fonte. O modelo nunca vê o id interno (o Assistente troca todo UUID por «[chave]», regra de privacidade do LX-15); então cada
// registro que uma consulta devolve ganha um campo «ref» curto (ra, rb, rc…), e o modelo cita «[[fonte:ra]]» no fim da frase. O servidor só aceita refs
// que ESTA pergunta recebeu, confere o registro na empresa (RLS) e devolve chips estruturados; marca desconhecida ou de outra pergunta some.

const maxFontes = 5

// IAFonte é um registro citado pela resposta, já conferido na empresa.
type IAFonte struct {
	Tipo   string    `json:"tipo" enum:"cliente,produto,venda,orcamento,conta_receber,conta_pagar"`
	ID     uuid.UUID `json:"id"`
	Rotulo string    `json:"rotulo" doc:"Texto do chip: o nome ou o número do registro"`
}

// tipoDaFerramenta diz que registro cada consulta devolve; consulta fora da lista não gera ref.
var tipoDaFerramenta = map[string]string{
	"buscar_clientes": "cliente", "buscar_produtos": "produto", "listar_contas_a_receber": "conta_receber", "listar_contas_a_pagar": "conta_pagar",
	"listar_orcamentos": "orcamento", "listar_orcamentos_para_retomar": "orcamento", "listar_vendas": "venda",
}

// instrucaoFontes entra no prompt só com o recurso ligado.
const instrucaoFontes = `

FONTES: cada registro devolvido pelas consultas traz um campo «ref» (ra, rb, rc…). Quando a sua resposta falar de um registro, termine a frase com [[fonte:ra]] usando só refs vistos nesta pergunta (no máximo 5 por resposta). Nunca invente refs e nunca escreva ids.`

var reMarcaFonte = regexp.MustCompile(`\s*\[\[fonte:([A-Za-z0-9_-]{1,40})\]\]`)

// coletorFontes guarda, nesta pergunta, o registro por trás de cada ref.
type coletorFontes struct {
	mu   sync.Mutex
	refs map[string]refFonte
	n    int
}

type refFonte struct {
	tipo string
	id   uuid.UUID
}

func novoColetor() *coletorFontes { return &coletorFontes{refs: map[string]refFonte{}} }

// ComRefs devolve cópias das consultas cujo resultado traz o campo «ref» em cada registro com id. As originais não mudam.
func (c *coletorFontes) ComRefs(tools []ai.ToolDef) []ai.ToolDef {
	out := make([]ai.ToolDef, len(tools))
	for i, t := range tools {
		out[i] = t
		tipo, ok := tipoDaFerramenta[t.Name]
		if !ok || !t.ReadOnly {
			continue
		}
		run := t.Run
		out[i].Run = func(ctx context.Context, args json.RawMessage) (any, error) {
			v, err := run(ctx, args)
			if err != nil || v == nil {
				return v, err
			}
			x, ok := resultadoJSON(v)
			if !ok {
				return v, nil
			}
			return c.marcar(x, tipo, 0), nil
		}
	}
	return out
}

func (c *coletorFontes) marcar(x any, tipo string, nivel int) any {
	if nivel > 4 {
		return x
	}
	switch v := x.(type) {
	case map[string]any:
		if s, ok := v["id"].(string); ok {
			if id, err := uuid.Parse(s); err == nil {
				c.mu.Lock()
				c.n++
				ref := refDe(c.n)
				c.refs[ref] = refFonte{tipo, id}
				c.mu.Unlock()
				v["ref"] = ref
			}
		}
		for k, e := range v {
			if _, lista := e.([]any); lista {
				v[k] = c.marcar(e, tipo, nivel+1)
			}
		}
	case []any:
		for i, e := range v {
			v[i] = c.marcar(e, tipo, nivel+1)
		}
	}
	return x
}

// Resolver tira as marcas do texto e devolve o texto limpo e as fontes válidas: ref desta pergunta, registro que existe na empresa, sem repetir.
func (c *coletorFontes) Resolver(ctx context.Context, tx pgx.Tx, texto string) (string, []IAFonte, error) {
	fontes := []IAFonte{}
	visto := map[uuid.UUID]bool{}
	var erro error
	limpo := reMarcaFonte.ReplaceAllStringFunc(texto, func(m string) string {
		ref := reMarcaFonte.FindStringSubmatch(m)[1]
		c.mu.Lock()
		r, ok := c.refs[ref]
		c.mu.Unlock()
		if !ok || visto[r.id] || len(fontes) >= maxFontes || erro != nil {
			return ""
		}
		rotulo, existe, err := rotuloDoRegistro(ctx, tx, r)
		if err != nil {
			erro = err
			return ""
		}
		if existe {
			visto[r.id] = true
			fontes = append(fontes, IAFonte{Tipo: r.tipo, ID: r.id, Rotulo: rotulo})
		}
		return ""
	})
	return strings.TrimSpace(limpo), fontes, erro
}

// rotuloDoRegistro confere o registro na empresa (a política de linha já isola) e devolve o texto do chip.
func rotuloDoRegistro(ctx context.Context, tx pgx.Tx, r refFonte) (string, bool, error) {
	var sql, prefixo string
	switch r.tipo {
	case "cliente":
		sql = `SELECT nome FROM pessoas WHERE id = $1 AND papel = 'cliente' AND deleted_at IS NULL` //nome:ok exige o papel de cliente
	case "produto":
		nome, ok, err := db.NomeDe(ctx, tx, "itens", r.id)
		return limpar(ai.RemoverDadosPessoais(nome), 60), ok, err
	case "venda":
		sql, prefixo = `SELECT 'nº ' || COALESCE(numero_venda::text, '') FROM pedidos WHERE id = $1 AND etapa = 'venda'`, "Venda "
	case "orcamento":
		sql, prefixo = `SELECT 'nº ' || COALESCE(numero_orcamento::text, '') FROM pedidos WHERE id = $1 AND etapa = 'orcamento'`, "Orçamento "
	case "conta_receber":
		sql, prefixo = `SELECT descricao FROM lancamentos WHERE id = $1 AND tipo = 'receber'`, "A receber: "
	case "conta_pagar":
		sql, prefixo = `SELECT descricao FROM lancamentos WHERE id = $1 AND tipo = 'pagar'`, "A pagar: "
	default:
		return "", false, nil
	}
	var nome string
	if err := tx.QueryRow(ctx, sql, r.id).Scan(&nome); err != nil {
		if err == pgx.ErrNoRows {
			return "", false, nil
		}
		return "", false, err
	}
	return prefixo + limpar(ai.RemoverDadosPessoais(nome), 60), true, nil
}

// filtroMarcas esconde as marcas «[[fonte:…]]» do texto que sai em tempo real: segura o que pode ser o começo de uma marca até saber.
type filtroMarcas struct{ buf string }

func (f *filtroMarcas) Empurrar(d string) string {
	f.buf += d
	var out strings.Builder
	for {
		i := strings.Index(f.buf, "[[")
		if i < 0 {
			if strings.HasSuffix(f.buf, "[") {
				out.WriteString(f.buf[:len(f.buf)-1])
				f.buf = "["
			} else {
				out.WriteString(f.buf)
				f.buf = ""
			}
			return out.String()
		}
		out.WriteString(strings.TrimRight(f.buf[:i], " "))
		f.buf = f.buf[i:]
		j := strings.Index(f.buf, "]]")
		if j < 0 {
			// Uma preferência pode ter até 200 caracteres. Nunca mostre uma marca parcial.
			return out.String()
		}
		f.buf = f.buf[j+2:]
	}
}

// refDe escreve o número da ref só com letras (ra, rb… rz, raa…): um dígito na marca reprovaria a conferência de números da resposta.
func refDe(n int) string {
	var b []byte
	for n > 0 {
		n--
		b = append([]byte{byte('a' + n%26)}, b...)
		n /= 26
	}
	return "r" + string(b)
}

// ---------- Sugestões de próxima pergunta (IA-V2-07) ----------

const maxSugestoes = 3

// instrucaoSugestoes entra no prompt só com o recurso ligado. A sugestão vai na mesma chamada: sem pedido extra ao provedor.
const instrucaoSugestoes = `

SUGESTÕES: depois da resposta, escreva até 3 perguntas curtas que a pessoa poderia fazer em seguida, cada uma no formato [[sugestao:texto da pergunta]], sem números, sem nomes de pessoas e sem dados pessoais. Se não houver boa sugestão, não escreva nenhuma.`

var reMarcaSugestao = regexp.MustCompile(`\s*\[\[sugestao:([^\]]*)\]\]`)

// ExtrairSugestoes tira as marcas de sugestão do texto e devolve até 3 perguntas curtas e limpas: o que o modelo escreveu passa pela remoção de dados
// pessoais, e a sugestão que mudaria com ela (tinha e-mail, documento, telefone, id) é descartada. Sem marcas, devolve o texto como veio.
func ExtrairSugestoes(texto string) (string, []string) {
	return extrairMarcas(texto, reMarcaSugestao, maxSugestoes, 80)
}

// extrairMarcas é o motor das marcas «[[nome:texto]]» curtas e limpas (sugestões e pedidos de memória): tira do texto, descarta a que mudaria
// com a remoção de dados pessoais, passa do tamanho ou repete, e devolve até max.
func extrairMarcas(resposta string, re *regexp.Regexp, max, tamanho int) (string, []string) {
	itens := []string{}
	visto := map[string]bool{}
	limpo := re.ReplaceAllStringFunc(resposta, func(m string) string {
		s := texto.Espacos(re.FindStringSubmatch(m)[1])
		if s == "" || len([]rune(s)) > tamanho || ai.RemoverDadosPessoais(s) != s || strings.ContainsAny(s, "<>[]") || visto[strings.ToLower(s)] || len(itens) >= max {
			return ""
		}
		visto[strings.ToLower(s)] = true
		itens = append(itens, limpar(s, tamanho))
		return ""
	})
	return strings.TrimSpace(limpo), itens
}
