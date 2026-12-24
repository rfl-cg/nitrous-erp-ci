package cadastros

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// CAD-04: restrição de uma pessoa para negociar. O mesmo trio (situação, motivo, liberar em) vale para o cliente
// (colunas venda_*) e, quando o fornecedor ganhar o dele (colunas compra_*), usa estas mesmas funções com outro prefixo.
// Três estados: liberado, em espera (só avisa) e bloqueado (impede). Passada a data de liberação, a LEITURA trata como
// liberado: não há job, a coluna fica como foi gravada e o histórico guarda quem mexeu.
const (
	RestricaoLiberado  = "liberado"
	RestricaoEmEspera  = "em_espera"
	RestricaoBloqueado = "bloqueado"

	restricaoMotivoMax = 300
)

// Restricao é o trio já normalizado. Efetiva diz o que vale hoje.
type Restricao struct {
	Situacao string
	Motivo   string
	LiberaEm string // AAAA-MM-DD ou vazio
}

// Efetiva devolve a restrição que vale na data `hoje` (AAAA-MM-DD): vencida a data de liberação, volta a «liberado» e some o motivo.
func (r Restricao) Efetiva(hoje string) Restricao {
	if r.Situacao == "" || r.Situacao == RestricaoLiberado || (r.LiberaEm != "" && r.LiberaEm <= hoje) {
		return Restricao{Situacao: RestricaoLiberado}
	}
	return r
}

// Aviso monta a frase mostrada ao negociar com a pessoa restrita; vazio quando está liberada.
func (r Restricao) Aviso(nome string) string {
	if r.Situacao != RestricaoEmEspera && r.Situacao != RestricaoBloqueado {
		return ""
	}
	t := fmt.Sprintf("%s está em espera para vender", nome)
	if r.Situacao == RestricaoBloqueado {
		t = fmt.Sprintf("%s está bloqueado para vender", nome)
	}
	if r.Motivo != "" {
		t += ": " + r.Motivo
	}
	if r.LiberaEm != "" {
		if d, ok := br.DataISO(r.LiberaEm); ok {
			t += " (libera em " + br.DataBRDe(d) + ")"
		}
	}
	return t + "."
}

// ValidarRestricao normaliza e valida o trio recebido. `situacao` nulo = não mexer (devolve ok=false). Liberado zera motivo e data;
// em espera e bloqueado pedem o motivo; a data, se vier, tem de ser futura. Os campos de erro levam o `prefixo` (ex.: «venda_» → «venda_motivo»; vazio no corpo próprio).
func ValidarRestricao(f apperr.Fields, prefixo string, situacao, motivo, liberaEm *string) (r Restricao, ok bool) {
	if situacao == nil {
		return Restricao{}, false
	}
	r.Situacao = strings.TrimSpace(*situacao)
	switch r.Situacao {
	case RestricaoLiberado:
		return Restricao{Situacao: RestricaoLiberado}, true
	case RestricaoEmEspera, RestricaoBloqueado:
	default:
		f.Add(prefixo+"situacao", "Escolha liberado, em espera ou bloqueado.")
		return r, true
	}
	if motivo != nil {
		r.Motivo = strings.TrimSpace(*motivo)
	}
	if r.Motivo == "" {
		f.Add(prefixo+"motivo", "Informe o motivo.")
	} else if utf8.RuneCountInString(r.Motivo) > restricaoMotivoMax {
		f.Add(prefixo+"motivo", fmt.Sprintf("O motivo aceita até %d caracteres.", restricaoMotivoMax))
	}
	if liberaEm != nil {
		if v := strings.TrimSpace(*liberaEm); v != "" {
			if _, ok := br.DataISO(v); !ok {
				f.Add(prefixo+"libera_em", br.MsgDataFormato)
			} else if v <= br.Hoje() {
				f.Add(prefixo+"libera_em", "A data de liberação deve ser depois de hoje.")
			} else {
				r.LiberaEm = v
			}
		}
	}
	return r, true
}

// comandoRestricao grava o trio só quando a entrada o traz (omitido mantém o atual). `prefixo` vem do código, nunca do usuário.
func comandoRestricao(id uuid.UUID, prefixo string, r Restricao, ok bool) []comando {
	if !ok {
		return nil
	}
	return []comando{{fmt.Sprintf(`UPDATE pessoas SET %[1]s_situacao = $2, %[1]s_motivo = $3, %[1]s_libera_em = $4::date WHERE id = $1`, prefixo),
		[]any{id, r.Situacao, num.Nz(r.Motivo), num.Nz(r.LiberaEm)}}}
}

// RestricaoSQL é a expressão SQL da situação que vale hoje (a volta pela data da leitura). `alias` é o da tabela pessoas e `hoje` o
// parâmetro (ex.: «$3») com a data de hoje no fuso do Brasil.
func RestricaoSQL(alias, prefixo, hoje string) string {
	return fmt.Sprintf(`(CASE WHEN %[1]s.%[2]s_libera_em IS NOT NULL AND %[1]s.%[2]s_libera_em <= %[3]s::date THEN 'liberado' ELSE %[1]s.%[2]s_situacao END)`, alias, prefixo, hoje)
}

// LerRestricao devolve o nome e a restrição vigente hoje da pessoa (cliente: prefixo «venda»). Fora da empresa (RLS) devolve ErrNoRows.
func LerRestricao(ctx context.Context, tx pgx.Tx, id uuid.UUID, prefixo string) (nome string, r Restricao, err error) {
	var libera *time.Time
	// x:ok sql: prefixo vem do código (só «venda»), nunca do usuário; id em $1
	err = tx.QueryRow(ctx, fmt.Sprintf(`SELECT nome, %[1]s_situacao, coalesce(%[1]s_motivo, ''), %[1]s_libera_em FROM pessoas WHERE id = $1`, prefixo), id).Scan(&nome, &r.Situacao, &r.Motivo, &libera)
	if libera != nil {
		r.LiberaEm = libera.Format(time.DateOnly)
	}
	return nome, r.Efetiva(br.Hoje()), err
}
