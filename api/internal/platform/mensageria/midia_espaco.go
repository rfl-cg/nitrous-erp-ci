package mensageria

// CONV-57a: os números sem cliente têm uma fatia do espaço dos arquivos (CotaDesconhecidos). Quem responde as conversas vê quanto ela
// está ocupada e apaga de uma vez os arquivos mais antigos desses números; o texto das conversas fica. Nunca é automático.

import (
	"context"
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
	AntesDe  time.Time `json:"antes_de" doc:"O corte desta faixa: passe este valor para apagar exatamente ela"`
	Arquivos int       `json:"arquivos"`
	Bytes    int64     `json:"bytes"`
}

// EspacoSemCadastro é o uso da fatia dos números sem cliente.
type EspacoSemCadastro struct {
	Arquivos int                      `json:"arquivos" doc:"Arquivos guardados das conversas sem cliente (os que contam na fatia)"`
	Bytes    int64                    `json:"bytes"`
	Cota     int64                    `json:"cota" doc:"Tamanho da fatia, em bytes"`
	Faixas   []FaixaEspacoSemCadastro `json:"faixas" doc:"O que dá para apagar por idade; fica de fora o número que hoje é de um cliente cadastrado"`
}

// ArquivosApagados é o resultado de apagar os arquivos antigos.
type ArquivosApagados struct {
	Arquivos int   `json:"arquivos"`
	Bytes    int64 `json:"bytes"`
}

type arquivoSemCadastro struct {
	msg, conversa uuid.UUID
	recebidaEm    time.Time
	tamanho       int64
	deCliente     bool // o número foi cadastrado depois: conta na fatia, mas não se apaga por aqui
}

// arquivosSemCadastro lê os arquivos das conversas sem cliente; travar segura as mensagens até o fim da transação.
func arquivosSemCadastro(ctx context.Context, tx pgx.Tx, travar bool) ([]arquivoSemCadastro, error) {
	trava := ""
	if travar {
		trava = " FOR UPDATE OF m"
	}
	rows, err := tx.Query(ctx, `SELECT m.id, c.id, c.contato, m.criado_em, a.tamanho FROM anexos a
		JOIN msg_conversa_msgs m ON m.id = a.entidade_id JOIN msg_conversas c ON c.id = m.conversa_id
		WHERE a.entidade = $1 AND c.pessoa_id IS NULL`+trava, EntidadeMidia)
	if err != nil {
		return nil, err
	}
	var contatos []string
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (arquivoSemCadastro, error) {
		var x arquivoSemCadastro
		var contato string
		err := r.Scan(&x.msg, &x.conversa, &contato, &x.recebidaEm, &x.tamanho)
		contatos = append(contatos, contato)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	cadastrado := map[string]bool{}
	for i, contato := range contatos {
		tem, visto := cadastrado[contato]
		if !visto {
			p, _ := pessoaPorTelefone(ctx, tx, contato)
			tem = p != nil
			cadastrado[contato] = tem
		}
		out[i].deCliente = tem
	}
	return out, nil
}

// EspacoDeSemCadastro diz quanto os números sem cliente ocupam e o que dá para apagar por idade (conversas.ver).
func (s *Service) EspacoDeSemCadastro(ctx context.Context) (EspacoSemCadastro, error) {
	out := EspacoSemCadastro{Cota: CotaDesconhecidos, Faixas: []FaixaEspacoSemCadastro{}}
	if err := perms.Require(ctx, PermConversasVer); err != nil {
		return out, err
	}
	agora := s.agora()
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		arquivos, err := arquivosSemCadastro(ctx, tx, false)
		if err != nil {
			return err
		}
		for _, a := range arquivos {
			out.Arquivos++
			out.Bytes += a.tamanho
		}
		for _, dias := range idadesDoEspaco {
			f := FaixaEspacoSemCadastro{Dias: dias, AntesDe: agora.Add(-time.Duration(dias) * 24 * time.Hour)}
			for _, a := range arquivos {
				if !a.deCliente && a.recebidaEm.Before(f.AntesDe) {
					f.Arquivos++
					f.Bytes += a.tamanho
				}
			}
			out.Faixas = append(out.Faixas, f)
		}
		return nil
	})
	return out, err
}

// ApagarArquivosSemCadastro apaga de uma vez os arquivos das mensagens anteriores a antesDe nas conversas sem cliente (conversas.responder,
// a mesma permissão de apagar um). As mensagens ficam, e cada arquivo entra na auditoria como o apagado um a um.
func (s *Service) ApagarArquivosSemCadastro(ctx context.Context, antesDe time.Time) (ArquivosApagados, error) {
	var out ArquivosApagados
	if err := perms.Require(ctx, PermConversasResponder); err != nil {
		return out, err
	}
	// um minuto de folga para o relógio; um corte no futuro apagaria o que ninguém viu na confirmação
	if antesDe.IsZero() || antesDe.After(s.agora().Add(time.Minute)) {
		return out, apperr.InvalidMsg("Informe o corte (uma data que já passou) dos arquivos a apagar.")
	}
	var chaves []string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		out = ArquivosApagados{}
		arquivos, err := arquivosSemCadastro(ctx, tx, true)
		if err != nil {
			return err
		}
		var alvo []arquivoSemCadastro
		var ids []uuid.UUID
		for _, a := range arquivos {
			if !a.deCliente && a.recebidaEm.Before(antesDe) {
				alvo, ids = append(alvo, a), append(ids, a.msg)
			}
		}
		if len(alvo) == 0 {
			return nil
		}
		if chaves, err = apagarArquivosTx(ctx, tx, ids); err != nil {
			return err
		}
		for _, a := range alvo {
			if err := audit.Log(ctx, tx, "conversa_mensagem", a.msg, "arquivo_apagado", map[string]any{"conversa_id": a.conversa, "tamanho": a.tamanho, "em_lote": true}); err != nil {
				return err
			}
			out.Arquivos++
			out.Bytes += a.tamanho
		}
		return nil
	})
	if err != nil {
		return ArquivosApagados{}, err
	}
	s.removerArquivos(ctx, chaves)
	return out, nil
}
