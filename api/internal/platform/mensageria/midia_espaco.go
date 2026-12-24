package mensageria

// CONV-57a: os números sem cadastro têm uma fatia do espaço dos arquivos (CotaDesconhecidos). Quem responde as conversas vê quanto ela
// está ocupada e apaga de uma vez os arquivos mais antigos desses números; o texto das conversas fica. Nunca é automático.
// Apaga-se só o conjunto que a pessoa viu: a contagem devolve um selo dos arquivos, e o apagar recusa se o conjunto mudou.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/perms"
)

// idadesDoEspaco são os cortes oferecidos, em dias; 0 = todos.
var idadesDoEspaco = []int{90, 30, 7, 0}

// FaixaEspacoSemCadastro é o que sairia ao apagar os arquivos mais antigos que um corte.
type FaixaEspacoSemCadastro struct {
	Dias     int       `json:"dias" doc:"Arquivos de mensagens recebidas há mais de tantos dias; 0 = todos"`
	AntesDe  time.Time `json:"antes_de" doc:"O corte desta faixa"`
	Arquivos int       `json:"arquivos"`
	Bytes    int64     `json:"bytes"`
	Tamanho  string    `json:"tamanho" doc:"Os bytes em MB, para quem confirma"`
	Selo     string    `json:"selo" doc:"Identifica o conjunto exato destes arquivos"`
}

// EspacoSemCadastro é o uso da fatia dos números sem cadastro.
type EspacoSemCadastro struct {
	Arquivos  int                      `json:"arquivos" doc:"Arquivos guardados de números que não estão em cadastro nenhum"`
	Bytes     int64                    `json:"bytes"`
	Cota      int64                    `json:"cota" doc:"Tamanho da fatia, em bytes"`
	ContadoEm time.Time                `json:"contado_em" doc:"Quando foi contado: o que chegar depois não é apagado"`
	Faixas    []FaixaEspacoSemCadastro `json:"faixas" doc:"O que dá para apagar por idade"`
}

// ConfirmacaoApagarArquivos é a faixa que a pessoa confirmou, copiada da contagem.
type ConfirmacaoApagarArquivos struct {
	AntesDe   time.Time `json:"antes_de" doc:"O antes_de da faixa"`
	ContadoEm time.Time `json:"contado_em" doc:"O contado_em da contagem"`
	Selo      string    `json:"selo" doc:"O selo da faixa" maxLength:"64"`
	Arquivos  int       `json:"arquivos" doc:"Quantos arquivos a faixa tem" minimum:"1"`
	Tamanho   string    `json:"tamanho" doc:"O tamanho da faixa, como veio" maxLength:"30"`
}

// ArquivosApagados é o resultado de apagar os arquivos antigos.
type ArquivosApagados struct {
	Arquivos int   `json:"arquivos"`
	Bytes    int64 `json:"bytes"`
}

type arquivoSemCadastro struct {
	id, msg, conversa uuid.UUID
	recebidaEm        time.Time
	tamanho           int64
}

// arquivosSemCadastro são os arquivos guardados (até «ate», se informado) das conversas cujo número não está em cadastro nenhum. É o
// conjunto que ocupa a fatia: a cota, a tela e o apagar usam este.
func arquivosSemCadastro(ctx context.Context, tx pgx.Tx, ate *time.Time) ([]arquivoSemCadastro, error) {
	rows, err := tx.Query(ctx, `SELECT a.id, m.id, c.id, m.criado_em, a.tamanho, c.contato FROM anexos a
		JOIN msg_conversa_msgs m ON m.id = a.entidade_id JOIN msg_conversas c ON c.id = m.conversa_id
		WHERE a.entidade = $1 AND c.pessoa_id IS NULL AND ($2::timestamptz IS NULL OR a.created_at <= $2) ORDER BY a.id`, EntidadeMidia, ate)
	if err != nil {
		return nil, err
	}
	var contatos []string
	todos, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (arquivoSemCadastro, error) {
		var x arquivoSemCadastro
		var contato string
		err := r.Scan(&x.id, &x.msg, &x.conversa, &x.recebidaEm, &x.tamanho, &contato)
		contatos = append(contatos, contato)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	cadastrado, err := numerosCadastrados(ctx, tx, contatos)
	if err != nil {
		return nil, err
	}
	out := todos[:0]
	for i, a := range todos {
		if !cadastrado[contatos[i]] {
			out = append(out, a)
		}
	}
	return out, nil
}

// faixaDe junta os arquivos anteriores a antesDe e a conta e o selo deles.
func faixaDe(arquivos []arquivoSemCadastro, antesDe time.Time) ([]arquivoSemCadastro, FaixaEspacoSemCadastro) {
	f := FaixaEspacoSemCadastro{AntesDe: antesDe}
	var out []arquivoSemCadastro
	var ids []string
	for _, a := range arquivos {
		if a.recebidaEm.Before(antesDe) {
			out, ids = append(out, a), append(ids, a.id.String())
			f.Arquivos++
			f.Bytes += a.tamanho
		}
	}
	slices.Sort(ids)
	soma := sha256.Sum256([]byte(strings.Join(ids, ",")))
	f.Selo, f.Tamanho = hex.EncodeToString(soma[:]), emMegabytes(f.Bytes)
	return out, f
}

func emMegabytes(b int64) string {
	mb := float64(b) / (1 << 20)
	if b > 0 && mb < 0.05 {
		return "menos de 0,1 MB"
	}
	return strings.Replace(strconv.FormatFloat(mb, 'f', 1, 64), ".", ",", 1) + " MB"
}

// EspacoDeSemCadastro diz quanto os números sem cadastro ocupam e o que dá para apagar por idade (conversas.ver).
func (s *Service) EspacoDeSemCadastro(ctx context.Context) (EspacoSemCadastro, error) {
	out := EspacoSemCadastro{Cota: CotaDesconhecidos, Faixas: []FaixaEspacoSemCadastro{}}
	if err := perms.Require(ctx, PermConversasVer); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// o relógio é o do banco, o mesmo que data os arquivos
		if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&out.ContadoEm); err != nil {
			return err
		}
		arquivos, err := arquivosSemCadastro(ctx, tx, &out.ContadoEm)
		if err != nil {
			return err
		}
		for _, a := range arquivos {
			out.Arquivos++
			out.Bytes += a.tamanho
		}
		for _, dias := range idadesDoEspaco {
			_, f := faixaDe(arquivos, out.ContadoEm.Add(-time.Duration(dias)*24*time.Hour))
			f.Dias = dias
			out.Faixas = append(out.Faixas, f)
		}
		return nil
	})
	return out, err
}

// ApagarArquivosSemCadastro apaga de uma vez os arquivos que a pessoa confirmou (conversas.responder, a mesma permissão de apagar um).
// As mensagens ficam, cada arquivo entra na auditoria como o apagado um a um, e o armazenamento é limpo depois, fora do pedido.
func (s *Service) ApagarArquivosSemCadastro(ctx context.Context, c ConfirmacaoApagarArquivos) (ArquivosApagados, error) {
	var out ArquivosApagados
	if err := perms.Require(ctx, PermConversasResponder); err != nil {
		return out, err
	}
	if c.AntesDe.IsZero() || c.ContadoEm.IsZero() || c.Selo == "" || c.AntesDe.After(c.ContadoEm) || c.ContadoEm.After(s.agora().Add(time.Minute)) {
		return out, apperr.InvalidMsg("Confirme o apagar com os dados da contagem dos arquivos.")
	}
	var chaves []string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		out, chaves = ArquivosApagados{}, nil
		// a mesma trava de guardar arquivo: dois apagamentos (ou um arquivo chegando) não passam juntos
		if err := travarArquivos(ctx, tx); err != nil {
			return err
		}
		arquivos, err := arquivosSemCadastro(ctx, tx, &c.ContadoEm)
		if err != nil {
			return err
		}
		alvo, f := faixaDe(arquivos, c.AntesDe)
		if len(alvo) == 0 || f.Selo != c.Selo || f.Arquivos != c.Arquivos || f.Tamanho != c.Tamanho {
			return apperr.Conflict("Os arquivos mudaram desde a confirmação. Confira os números de novo antes de apagar.")
		}
		ids := make([]uuid.UUID, len(alvo))
		conversa := map[uuid.UUID]uuid.UUID{}
		for i, a := range alvo {
			ids[i], conversa[a.msg] = a.msg, a.conversa
		}
		apagados, err := apagarArquivosTx(ctx, tx, ids)
		if err != nil {
			return err
		}
		lote := &pgx.Batch{}
		for _, a := range apagados {
			sql, args := audit.Comando(ctx, "conversa_mensagem", a.msg, "arquivo_apagado", map[string]any{"conversa_id": conversa[a.msg], "tamanho": a.tamanho, "em_lote": true})
			lote.Queue(sql, args...)
			chaves = append(chaves, a.chave)
			out.Arquivos++
			out.Bytes += a.tamanho
		}
		return tx.SendBatch(ctx, lote).Close()
	})
	if err != nil {
		return ArquivosApagados{}, err
	}
	s.removerDepois(ctx, chaves)
	return out, nil
}
