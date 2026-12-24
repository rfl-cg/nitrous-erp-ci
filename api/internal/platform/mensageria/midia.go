package mensageria

// L5: o arquivo que o cliente manda no WhatsApp (foto, áudio, documento). A mensagem entra na caixa na hora, com «baixando»; o arquivo
// é baixado em seguida, conferido pelo conteúdo e guardado como anexo comum (tabela anexos, entidade EntidadeMidia, uma por mensagem).
// Sai junto com a conversa: retenção (LimparMidias) e anonimização do titular (ApagarMidiaDasConversas).

import (
	"context"
	"errors"
	"log/slog"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/arquivo"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/whatsapp"
)

// EntidadeMidia é a entidade dos anexos que vieram pela caixa de conversas (entidade_id = a mensagem). As rotas comuns de anexo não a
// conhecem: o arquivo só sai pela conversa, com conversas.ver.
const EntidadeMidia = "conversa_midia"

// Estados do arquivo de uma mensagem (msg_conversa_msgs.midia_estado).
const (
	MidiaBaixando = "baixando"
	MidiaGuardada = "guardada"
	MidiaGrande   = "grande"
	MidiaTipo     = "tipo"
	MidiaCota     = "cota"
	MidiaFalhou   = "falhou"
	MidiaApagada  = "apagada"
)

const (
	// MaxMidia é o maior arquivo recebido que se guarda.
	MaxMidia       = 16 << 20
	prazoMidia     = 2 * time.Minute
	tentativasDe   = 3
	lotesDeMidia   = 500
	nomeMidiaMax   = 80
	downloadsJunto = 4 // no máximo 4 × MaxMidia na memória
)

var (
	// CotaMidia é o espaço que os arquivos recebidos de uma empresa podem ocupar. Os planos ainda não têm cota de armazenamento: este é
	// o teto único até terem (variável: os testes a encurtam).
	CotaMidia int64 = 1 << 30
	// RetencaoMidia é por quanto tempo o arquivo recebido fica guardado; o texto da conversa continua.
	RetencaoMidia = 180 * 24 * time.Hour
	// EsperaMidia é a espera entre as tentativas de baixar (os testes a encurtam).
	EsperaMidia = 3 * time.Second
)

// BaixadorDeMidia é opcional: o provedor que baixa o arquivo de uma mensagem recebida. ref é o que o webhook trouxe (o id da mensagem
// na Evolution, o id da mídia na Meta). Acima de max bytes: whatsapp.ErrMidiaGrande.
type BaixadorDeMidia interface {
	BaixarMidia(ctx context.Context, conta Conta, ref string, max int) ([]byte, error)
}

// ArquivoMensagem é o arquivo de uma mensagem recebida, na leitura da conversa.
type ArquivoMensagem struct {
	Estado  string `json:"estado" enum:"baixando,guardada,grande,tipo,cota,falhou,apagada" doc:"guardada = dá para abrir; grande, tipo e cota = não foi guardado; apagada = saiu pela retenção ou pela privacidade"`
	Nome    string `json:"nome"`
	Mime    string `json:"mime"`
	Tamanho int64  `json:"tamanho"`
}

// baixarDepois baixa e guarda o arquivo fora do webhook (que não pode esperar).
func (s *Service) baixarDepois(ctx context.Context, e EntradaNova, m recebida) {
	ctx = context.WithoutCancel(ctx)
	jobs.Go(ctx, "mensageria: baixar o arquivo recebido", func() {
		s.vagasMidia <- struct{}{}
		defer func() { <-s.vagasMidia }()
		ctx, cancel := context.WithTimeout(ctx, prazoMidia)
		defer cancel()
		estado, err := s.guardarMidia(ctx, e, m)
		if err != nil {
			slog.Warn("mensageria: não guardei o arquivo recebido", "mensagem", e.MsgID, "estado", estado, "err", Mascarar(err.Error()))
		}
		if estado == MidiaGuardada {
			return
		}
		// o prazo do download não pode impedir de anotar o motivo
		fim, c := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer c()
		_ = s.db.TxRegistrando(fim, "mensageria: estado do arquivo recebido", func(tx pgx.Tx) error {
			_, err := tx.Exec(fim, `UPDATE msg_conversa_msgs SET midia_estado = $2 WHERE id = $1 AND midia_estado = 'baixando'`, e.MsgID, estado)
			return err
		})
	})
}

// guardarMidia devolve o estado em que o arquivo ficou.
func (s *Service) guardarMidia(ctx context.Context, e EntradaNova, m recebida) (string, error) {
	dados, err := s.baixarDoProvedor(ctx, e, m.Ref)
	if errors.Is(err, whatsapp.ErrMidiaGrande) {
		return MidiaGrande, nil
	}
	if err != nil {
		return MidiaFalhou, err
	}
	if len(dados) > MaxMidia {
		return MidiaGrande, nil
	}
	mime, ext, ok := arquivo.Recebido(dados, m.NomeArquivo)
	if !ok {
		return MidiaTipo, nil
	}
	base := texto.NomeArquivo(m.NomeArquivo, m.Categoria, nomeMidiaMax)
	base = strings.TrimSuffix(base, path.Ext(base))
	if base == "" {
		base = m.Categoria
	}
	id := uuid.Must(uuid.NewV7())
	chave := anexo.Chave(e.Tenant, EntidadeMidia, e.MsgID, id)
	estado, gravou := MidiaGuardada, false
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		estado = MidiaGuardada
		// uma empresa de cada vez: a conta do espaço não pode ser passada por dois arquivos juntos
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('conversa_midia:' || app_tenant()::text, 0))`); err != nil {
			return err
		}
		var atual string
		if err := tx.QueryRow(ctx, `SELECT midia_estado FROM msg_conversa_msgs WHERE id = $1 FOR UPDATE`, e.MsgID).Scan(&atual); err != nil {
			return err
		}
		if atual != MidiaBaixando { // apagada enquanto baixava (privacidade): não grava
			estado = atual
			return nil
		}
		var usado int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(tamanho), 0) FROM anexos WHERE entidade = $1`, EntidadeMidia).Scan(&usado); err != nil {
			return err
		}
		if usado+int64(len(dados)) > CotaMidia {
			estado = MidiaCota
			return nil
		}
		if err := s.Arquivos.Put(ctx, chave, dados); err != nil {
			return err
		}
		gravou = true
		if err := anexo.Inserir(ctx, tx, anexo.Linha{ID: id, Entidade: EntidadeMidia, Dono: e.MsgID, Nome: base + ext, Mime: mime, Tamanho: int64(len(dados)), Chave: chave}); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE msg_conversa_msgs SET midia_estado = 'guardada' WHERE id = $1`, e.MsgID)
		return err
	})
	if err != nil {
		if gravou {
			storage.Remover(context.WithoutCancel(ctx), s.Arquivos, chave, "mensageria.midia.desfazer")
		}
		return MidiaFalhou, err
	}
	return estado, nil
}

func (s *Service) baixarDoProvedor(ctx context.Context, e EntradaNova, ref string) ([]byte, error) {
	var canal *canalInterno
	var conta Conta
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if canal, err = canalDoTipo(ctx, tx, CanalWhatsApp); err != nil || canal == nil || canal.id != e.CanalID {
			return errors.Join(err, errors.New("canal da mensagem não encontrado"))
		}
		conta, err = s.abrirConta(canal, e.Tenant)
		return err
	}); err != nil {
		return nil, err
	}
	p := s.provedor(canal.provedor)
	b, ok := p.(BaixadorDeMidia)
	if !ok || !p.Disponivel() {
		return nil, errors.New("o provedor do canal não baixa arquivos")
	}
	conta, err := s.completarConta(ctx, canal, conta)
	if err != nil {
		return nil, err
	}
	var dados []byte
	for i := 1; ; i++ {
		dados, err = b.BaixarMidia(ctx, conta, ref, MaxMidia)
		if err == nil || errors.Is(err, whatsapp.ErrMidiaGrande) || i == tentativasDe {
			return dados, err
		}
		if e := espera.Dormir(ctx, time.Duration(i)*EsperaMidia); e != nil {
			return nil, err
		}
	}
}

// ArquivoDaConversa devolve o arquivo guardado de uma mensagem (conversas.ver, a mesma permissão de ler a conversa).
func (s *Service) ArquivoDaConversa(ctx context.Context, conversa, msg uuid.UUID) (nome, mime string, dados []byte, err error) {
	if err = perms.Require(ctx, PermConversasVer); err != nil {
		return "", "", nil, err
	}
	var chave string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT a.nome, a.mime, a.storage_key FROM msg_conversa_msgs m
			JOIN anexos a ON a.entidade = $3 AND a.entidade_id = m.id WHERE m.id = $2 AND m.conversa_id = $1`, conversa, msg, EntidadeMidia).Scan(&nome, &mime, &chave)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Arquivo")
		}
		return err
	})
	if err != nil {
		return "", "", nil, err
	}
	if s.Arquivos == nil {
		return "", "", nil, apperr.NotFound("Arquivo")
	}
	dados, err = s.Arquivos.Get(ctx, chave)
	return nome, mime, dados, err
}

// ApagarMidiaDasConversas tira os arquivos das mensagens das conversas do filtro (cond sobre msg_conversas c) na transação de quem
// chama e devolve as chaves para apagar do armazenamento depois. Quem chama é a anonimização do titular.
func ApagarMidiaDasConversas(ctx context.Context, tx pgx.Tx, cond string, args ...any) ([]string, error) {
	// x:ok sql: cond é literal de quem chama; os valores vão em args
	alvo := `SELECT m.id FROM msg_conversa_msgs m JOIN msg_conversas c ON c.id = m.conversa_id WHERE (` + cond + `) AND m.midia_estado <> ''`
	// primeiro a marca: ela espera o download que está gravando e impede o que ainda vai gravar; depois o anexo sai
	// x:ok sql: alvo é o texto acima (cond literal de quem chama); a entidade é constante e os valores vão em args
	if _, err := tx.Exec(ctx, `UPDATE msg_conversa_msgs SET midia_estado = 'apagada' WHERE id IN (`+alvo+`)`, args...); err != nil {
		return nil, err
	}
	// x:ok sql: alvo é o texto acima (cond literal de quem chama); a entidade é constante e os valores vão em args
	rows, err := tx.Query(ctx, `DELETE FROM anexos WHERE entidade = '`+EntidadeMidia+`' AND entidade_id IN (`+alvo+`) RETURNING storage_key`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// LimparMidias apaga os arquivos recebidos há mais de RetencaoMidia: a linha do anexo sai e a chave vai para a fila de remoção, que a
// varredura diária cumpre (e repete se falhar). Devolve quantos saíram.
func (s *Service) LimparMidias(ctx context.Context) (int, error) {
	corte := s.agora().Add(-RetencaoMidia)
	n := 0
	err := jobs.PorEmpresa(ctx, s.db.Sys, `SELECT id FROM tenants WHERE $1::timestamptz IS NOT NULL`, corte, "mensageria: arquivos antigos", "WhatsApp", func(tctx context.Context) error {
		return s.db.Tx(tctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(tctx, `WITH v AS (SELECT id FROM msg_conversa_msgs WHERE midia_estado = 'guardada' AND criado_em < $1 LIMIT $3 FOR UPDATE SKIP LOCKED),
				a AS (DELETE FROM anexos WHERE entidade = $2 AND entidade_id IN (SELECT id FROM v) RETURNING storage_key),
				f AS (INSERT INTO arquivos_remocao_pendente (id, storage_key, origem) SELECT gen_random_uuid(), storage_key, $2 FROM a ON CONFLICT DO NOTHING)
				UPDATE msg_conversa_msgs SET midia_estado = 'apagada' WHERE id IN (SELECT id FROM v)`, corte, EntidadeMidia, lotesDeMidia)
			n += int(tag.RowsAffected())
			return err
		})
	})
	return n, err
}
