package mensageria

// L5: o arquivo que o cliente manda no WhatsApp (foto, áudio, documento). A mensagem entra na caixa na hora, com «baixando»; o arquivo
// é baixado em seguida, conferido pelo conteúdo e guardado como anexo comum (tabela anexos, entidade EntidadeMidia, uma por mensagem).
// O que falta baixar fica no banco (a referência do provedor e as tentativas): a retomada continua depois de uma queda, até o prazo do
// provedor. Cada número tem um teto por dia, os números sem cliente têm uma fatia própria do espaço da empresa, e quem responde as
// conversas pode apagar um arquivo. Sai junto com a conversa: retenção (LimparMidias) e anonimização (ApagarMidiaDasConversas).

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
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/retencao"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/whatsapp"
)

// EntidadeMidia é a entidade dos anexos que vieram pela caixa de conversas (entidade_id = a mensagem). As rotas comuns de anexo não a
// conhecem: o arquivo só sai pela conversa, com conversas.ver.
const EntidadeMidia = "conversa_midia"

// Estados do arquivo de uma mensagem (msg_conversa_msgs.midia_estado).
const (
	MidiaBaixando   = "baixando"
	MidiaAguardando = "aguardando" // uma tentativa falhou; a retomada tenta de novo
	MidiaGuardada   = "guardada"
	MidiaGrande     = "grande"
	MidiaTipo       = "tipo"
	MidiaCota       = "cota"   // o espaço da empresa (ou a fatia dos números sem cliente) está cheio
	MidiaLimite     = "limite" // o número passou do teto do dia
	MidiaFalhou     = "falhou"
	MidiaApagada    = "apagada"
)

const (
	// MaxMidia é o maior arquivo recebido que se guarda.
	MaxMidia            = 16 << 20
	prazoMidia          = 2 * time.Minute
	arrendamentoMidia   = prazoMidia + time.Minute // enquanto vale, ninguém mais tenta o mesmo arquivo
	lotesDeMidia        = 500
	retomadaPorEmpresa  = 10
	nomeMidiaMax        = 80
	refMidiaMax         = 300
	downloadsJunto      = 4  // no máximo 4 × MaxMidia na memória
	downloadsPorEmpresa = 2  // uma empresa com muitos arquivos não toma as vagas das outras
	avisoDeEspaco       = 80 // % da cota em que o sino avisa
)

// TetoDiario é quanto um número pode deixar guardado em 24 horas.
type TetoDiario struct {
	Arquivos int
	Bytes    int64
}

var (
	// CotaMidia é o espaço que os arquivos recebidos de uma empresa podem ocupar. Os planos ainda não têm cota de armazenamento: este é
	// o teto único até terem (variável: os testes a encurtam).
	CotaMidia int64 = 1 << 30
	// CotaDesconhecidos é a parte da cota que os números sem cliente podem ocupar: o resto é sempre dos clientes.
	CotaDesconhecidos int64 = 256 << 20
	// TetoContato e TetoDesconhecido limitam o que um número deixa em um dia.
	TetoContato      = TetoDiario{Arquivos: 40, Bytes: 100 << 20}
	TetoDesconhecido = TetoDiario{Arquivos: 10, Bytes: 32 << 20}
	// RetencaoMidia é por quanto tempo o arquivo recebido fica guardado; o texto da conversa continua.
	RetencaoMidia = 180 * 24 * time.Hour
	// PrazoBaixarMidia é até quando se tenta baixar: depois disso o endereço do provedor não vale mais.
	PrazoBaixarMidia = 24 * time.Hour
	// TentativasMidia e EsperaMidia: a espera cresce a cada tentativa (30 s, 2 min, 10 min, 1 h, 6 h).
	TentativasMidia = 6
	EsperaMidia     = 30 * time.Second
	// IntervaloRetomada é de quanto em quanto tempo se procura o que ficou por baixar.
	IntervaloRetomada = time.Minute
)

var fatoresDeEspera = []int{1, 4, 20, 120, 720}

func esperaDaTentativa(n int) time.Duration {
	return EsperaMidia * time.Duration(fatoresDeEspera[min(max(n, 1), len(fatoresDeEspera))-1])
}

// BaixadorDeMidia é opcional: o provedor que baixa o arquivo de uma mensagem recebida. ref é o que o webhook trouxe (o id da mensagem
// na Evolution, o id da mídia na Meta). Acima de max bytes: whatsapp.ErrMidiaGrande.
type BaixadorDeMidia interface {
	BaixarMidia(ctx context.Context, conta Conta, ref string, max int) ([]byte, error)
}

// ArquivoMensagem é o arquivo de uma mensagem recebida, na leitura da conversa.
type ArquivoMensagem struct {
	Estado  string `json:"estado" enum:"baixando,aguardando,guardada,grande,tipo,cota,limite,falhou,apagada" doc:"guardada = é possível abrir; aguardando = o download falhou e será repetido; grande, tipo, cota e limite = não foi armazenado; apagada = excluída por um usuário, pela retenção ou pela privacidade"`
	Nome    string `json:"nome"`
	Mime    string `json:"mime"`
	Tamanho int64  `json:"tamanho"`
	Leitura string `json:"leitura" enum:",ia,planilha,grande" doc:"«Ler pedido»: ia = lê com IA; planilha = lê sem IA; grande = excede o teto do leitor; vazio: não lê"`
}

// pendenteDeMidia é o que uma tentativa precisa saber.
type pendenteDeMidia struct {
	id, canal            uuid.UUID
	ref, categoria, nome string
	tentativa            int
	recebidaEm           time.Time
}

// baixarDepois põe o arquivo na fila de download, fora do webhook (que não pode esperar). ctx já é da empresa dona.
func (s *Service) baixarDepois(ctx context.Context, msg uuid.UUID) {
	p, ok := authctx.From(ctx)
	if !ok || s.Arquivos == nil {
		return
	}
	daEmpresa, entrou := s.entrarNaFila(p.TenantID, msg)
	if !entrou {
		return
	}
	ctx = context.WithoutCancel(ctx)
	jobs.Go(ctx, "mensageria: baixar o arquivo recebido", func() {
		defer s.sairDaFila(msg)
		daEmpresa <- struct{}{} // primeiro a vaga da empresa: quem tem muitos arquivos espera sem ocupar as vagas comuns
		defer func() { <-daEmpresa }()
		s.vagasMidia <- struct{}{}
		defer func() { <-s.vagasMidia }()
		ctx, cancel := context.WithTimeout(ctx, prazoMidia)
		defer cancel()
		if err := s.tentarMidia(ctx, msg); err != nil {
			slog.WarnContext(ctx, "mensageria: não foi possível armazenar o arquivo recebido", "mensagem", msg, "err", Mascarar(err.Error()))
		}
	})
}

func (s *Service) entrarNaFila(tenant, msg uuid.UUID) (chan struct{}, bool) {
	s.midiaMu.Lock()
	defer s.midiaMu.Unlock()
	if s.midiaNaFila[msg] {
		return nil, false
	}
	s.midiaNaFila[msg] = true
	vagas := s.midiaPorEmpresa[tenant]
	if vagas == nil {
		vagas = make(chan struct{}, downloadsPorEmpresa)
		s.midiaPorEmpresa[tenant] = vagas
	}
	return vagas, true
}

func (s *Service) sairDaFila(msg uuid.UUID) {
	s.midiaMu.Lock()
	defer s.midiaMu.Unlock()
	delete(s.midiaNaFila, msg)
}

// tentarMidia reserva o arquivo (só uma tentativa por vez, mesmo com várias réplicas), baixa, guarda e anota como ficou.
func (s *Service) tentarMidia(ctx context.Context, msg uuid.UUID) error {
	m := pendenteDeMidia{id: msg}
	agora := s.agora()
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `UPDATE msg_conversa_msgs m SET midia_estado = 'baixando', midia_tentativas = m.midia_tentativas + 1, midia_proxima = $2
			FROM msg_conversas c WHERE c.id = m.conversa_id AND m.id = $1 AND m.midia_estado IN ('baixando', 'aguardando') AND (m.midia_proxima IS NULL OR m.midia_proxima <= $3)
			RETURNING c.canal_id, m.midia_ref, m.midia_categoria, m.midia_nome, m.midia_tentativas, m.criado_em`, msg, agora.Add(arrendamentoMidia), agora).
			Scan(&m.canal, &m.ref, &m.categoria, &m.nome, &m.tentativa, &m.recebidaEm)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // já resolvido, apagado ou com outra tentativa em andamento
	}
	if err != nil {
		return err
	}
	estado, erro := s.guardarMidia(ctx, m)
	if estado == MidiaGuardada {
		return erro
	}
	var proxima *time.Time
	if estado == MidiaFalhou && m.tentativa < TentativasMidia && s.agora().Sub(m.recebidaEm) < PrazoBaixarMidia {
		quando := s.agora().Add(esperaDaTentativa(m.tentativa))
		estado, proxima = MidiaAguardando, &quando
	}
	// o prazo do download não pode impedir de anotar o motivo
	fim, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return errors.Join(erro, s.db.Tx(fim, func(tx pgx.Tx) error {
		_, err := tx.Exec(fim, `UPDATE msg_conversa_msgs SET midia_estado = $2, midia_proxima = $3,
				midia_ref = CASE WHEN $2 = 'aguardando' THEN midia_ref ELSE '' END,
				midia_nome = CASE WHEN $2 = 'aguardando' THEN midia_nome ELSE '' END,
				midia_categoria = CASE WHEN $2 = 'aguardando' THEN midia_categoria ELSE '' END
			WHERE id = $1 AND midia_estado = 'baixando'`, m.id, estado, proxima)
		return err
	}))
}

// guardarMidia devolve o estado em que o arquivo ficou (MidiaFalhou = dá para tentar de novo).
func (s *Service) guardarMidia(ctx context.Context, m pendenteDeMidia) (string, error) {
	p := authctx.Atual(ctx)
	dados, err := s.baixarDoProvedor(ctx, p.TenantID, m.canal, m.ref)
	if errors.Is(err, whatsapp.ErrMidiaGrande) {
		return MidiaGrande, nil
	}
	if err != nil {
		return MidiaFalhou, err
	}
	if len(dados) > MaxMidia {
		return MidiaGrande, nil
	}
	mime, ext, ok := arquivo.Recebido(dados, m.nome)
	if !ok {
		return MidiaTipo, nil
	}
	base := texto.NomeArquivo(m.nome, m.categoria, nomeMidiaMax)
	base = strings.TrimSuffix(base, path.Ext(base))
	if base == "" {
		base = m.categoria
	}
	id := uuid.Must(uuid.NewV7())
	chave := anexo.Chave(p.TenantID, EntidadeMidia, m.id, id)
	estado, gravou := MidiaGuardada, false
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		estado = MidiaGuardada
		// uma empresa de cada vez: os tetos não podem ser passados por dois arquivos juntos
		if err := travarArquivos(ctx, tx); err != nil {
			return err
		}
		var atual, contato string
		var conversa uuid.UUID
		var pessoa *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT m.midia_estado, c.id, c.pessoa_id, c.contato FROM msg_conversa_msgs m JOIN msg_conversas c ON c.id = m.conversa_id
			WHERE m.id = $1 FOR UPDATE OF m`, m.id).Scan(&atual, &conversa, &pessoa, &contato); err != nil {
			return err
		}
		if atual != MidiaBaixando { // apagada enquanto baixava (privacidade): não grava
			estado = atual
			return nil
		}
		cadastrado := pessoa != nil
		if !cadastrado { // qualquer cadastro, também o feito depois da primeira mensagem
			tem, err := numerosCadastrados(ctx, tx, []string{contato})
			if err != nil {
				return err
			}
			cadastrado = tem[contato]
		}
		teto := TetoContato
		if !cadastrado {
			teto = TetoDesconhecido
		}
		tam := int64(len(dados))
		var doDia int
		var bytesDoDia int64
		if err := tx.QueryRow(ctx, `SELECT count(*)::int, coalesce(sum(a.tamanho), 0) FROM anexos a JOIN msg_conversa_msgs m ON m.id = a.entidade_id
			WHERE a.entidade = $1 AND m.conversa_id = $2 AND a.created_at > now() - interval '24 hours'`, EntidadeMidia, conversa).Scan(&doDia, &bytesDoDia); err != nil {
			return err
		}
		if doDia >= teto.Arquivos || bytesDoDia+tam > teto.Bytes {
			estado = MidiaLimite
			s.avisarEspaco(ctx, tx, "limite", "Um número excedeu o limite diário de arquivos nas conversas: os próximos arquivos dele não serão armazenados.")
			return nil
		}
		var usado, semCliente int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(a.tamanho), 0), coalesce(sum(a.tamanho) FILTER (WHERE c.pessoa_id IS NULL), 0)
			FROM anexos a JOIN msg_conversa_msgs m ON m.id = a.entidade_id JOIN msg_conversas c ON c.id = m.conversa_id WHERE a.entidade = $1`, EntidadeMidia).Scan(&usado, &semCliente); err != nil {
			return err
		}
		if usado+tam > CotaMidia {
			estado = MidiaCota
			s.avisarEspaco(ctx, tx, "cheio", "O espaço dos arquivos das conversas está esgotado: os novos arquivos não são armazenados. Exclua os que não forem necessários.")
			return nil
		}
		// «semCliente» (conversas sem cliente) é o máximo do que ocupa a fatia; só perto dela vale tirar os números de outros cadastros
		if !cadastrado && semCliente+tam > CotaDesconhecidos {
			ocupam, err := arquivosSemCadastro(ctx, tx, nil)
			if err != nil {
				return err
			}
			semCliente = 0
			for _, a := range ocupam {
				semCliente += a.tamanho
			}
		}
		if !cadastrado && semCliente+tam > CotaDesconhecidos {
			estado = MidiaCota
			s.avisarEspaco(ctx, tx, "sem-cliente", "O espaço para arquivos de números sem cadastro está esgotado. Use «Liberar espaço» nas Conversas para excluir os antigos ou cadastre o cliente.")
			return nil
		}
		if err := s.Arquivos.Put(ctx, chave, dados); err != nil {
			return err
		}
		gravou = true
		if err := anexo.Inserir(ctx, tx, anexo.Linha{ID: id, Entidade: EntidadeMidia, Dono: m.id, Nome: base + ext, Mime: mime, Tamanho: tam, Chave: chave}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE msg_conversa_msgs SET midia_estado = 'guardada', midia_ref = '', midia_nome = '', midia_categoria = '', midia_proxima = NULL WHERE id = $1`, m.id); err != nil {
			return err
		}
		if marca := CotaMidia * avisoDeEspaco / 100; usado < marca && usado+tam >= marca {
			s.avisarEspaco(ctx, tx, "quase", "Os arquivos das conversas já ocupam 80% do espaço. Exclua os que não forem necessários.")
		}
		return nil
	})
	if err != nil {
		if gravou {
			storage.Remover(context.WithoutCancel(ctx), s.Arquivos, chave, "mensageria.midia.desfazer")
		}
		return MidiaFalhou, err
	}
	return estado, nil
}

// travarArquivos segura, até o fim da transação, quem guarda ou apaga em lote os arquivos das conversas da empresa.
func travarArquivos(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('conversa_midia:' || app_tenant()::text, 0))`)
	return err
}

// avisarEspaco toca o sino de quem pode apagar, no máximo uma vez por dia e por assunto; falhar não impede guardar o arquivo.
func (s *Service) avisarEspaco(ctx context.Context, tx pgx.Tx, assunto, mensagem string) {
	if s.AoFaltarEspaco == nil {
		return
	}
	evento := uuid.NewSHA1(authctx.Atual(ctx).TenantID, []byte("conversa_midia:"+assunto+":"+br.Hoje()))
	if err := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error { return s.AoFaltarEspaco(ctx, sp, evento, mensagem) }); err != nil {
		slog.WarnContext(ctx, "mensageria: não avisei do espaço dos arquivos", "err", Mascarar(err.Error()))
	}
}

func (s *Service) baixarDoProvedor(ctx context.Context, tenant, canalID uuid.UUID, ref string) ([]byte, error) {
	var canal *canalInterno
	var conta Conta
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if canal, err = canalDoTipo(ctx, tx, CanalWhatsApp); err != nil || canal == nil || canal.id != canalID {
			return errors.Join(err, errors.New("canal da mensagem não encontrado"))
		}
		conta, err = s.abrirConta(canal, tenant)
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
	return b.BaixarMidia(ctx, conta, ref, MaxMidia)
}

// RetomarMidias põe de novo na fila o que ficou por baixar (queda, reinício ou tentativa que falhou) e desiste do que passou do prazo
// do provedor. Cada empresa entra com até retomadaPorEmpresa arquivos por passada. Devolve quantos voltaram à fila.
func (s *Service) RetomarMidias(ctx context.Context) (int, error) {
	if s.Arquivos == nil {
		return 0, nil
	}
	agora, total := s.agora(), 0
	err := jobs.PorEmpresa(ctx, s.db.Sys, `SELECT tenant_id FROM msg_canais WHERE tipo = 'whatsapp' AND instancia IS NOT NULL AND $1::timestamptz IS NOT NULL`, agora,
		"mensageria: arquivos por baixar", "WhatsApp", func(tctx context.Context) error {
			var ids []uuid.UUID
			err := s.db.Tx(tctx, func(tx pgx.Tx) error {
				if _, err := tx.Exec(tctx, `UPDATE msg_conversa_msgs SET midia_estado = 'falhou', midia_ref = '', midia_nome = '', midia_categoria = '', midia_proxima = NULL
					WHERE midia_estado IN ('baixando', 'aguardando') AND criado_em < $1 AND (midia_proxima IS NULL OR midia_proxima <= $2)`, agora.Add(-PrazoBaixarMidia), agora); err != nil {
					return err
				}
				rows, err := tx.Query(tctx, `SELECT id FROM msg_conversa_msgs WHERE midia_estado IN ('baixando', 'aguardando') AND (midia_proxima IS NULL OR midia_proxima <= $1)
					ORDER BY midia_tentativas, criado_em LIMIT $2`, agora, retomadaPorEmpresa)
				if err != nil {
					return err
				}
				ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
				return err
			})
			for _, id := range ids {
				s.baixarDepois(tctx, id)
			}
			total += len(ids)
			return err
		})
	return total, err
}

// iniciarRetomada procura, de tempos em tempos, o que ficou por baixar, até ctx terminar.
func (s *Service) iniciarRetomada(ctx context.Context) {
	rotina := jobs.Rotina{Rotulo: "mensageria: arquivos por baixar", Intervalo: IntervaloRetomada}
	jobs.Anunciar(ctx, rotina)
	for ctx.Err() == nil {
		_ = jobs.Acompanhada(ctx, rotina, func(ctx context.Context) error {
			_, err := s.RetomarMidias(ctx)
			if err != nil && ctx.Err() == nil {
				observ.Falha(ctx, "mensageria.arquivos", err)
			}
			return err
		})
		_ = espera.Dormir(ctx, IntervaloRetomada) // cancelado: o laço confere o contexto e sai
	}
}

// ClienteDoArquivo confere que a mensagem com arquivo guardado é da conversa (conversas.ver) e devolve o cliente dela: o da conversa
// ou, se o número foi cadastrado depois, o único cliente ativo com este telefone. nil = sem cliente certo (nenhum, ou mais de um).
func (s *Service) ClienteDoArquivo(ctx context.Context, conversa, msg uuid.UUID) (cliente *uuid.UUID, err error) {
	if err = perms.Require(ctx, PermConversasVer); err != nil {
		return nil, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var contato string
		err := tx.QueryRow(ctx, `SELECT c.pessoa_id, c.contato FROM msg_conversa_msgs m JOIN msg_conversas c ON c.id = m.conversa_id
			WHERE m.id = $2 AND c.id = $1 AND m.midia_estado = 'guardada'`, conversa, msg).Scan(&cliente, &contato)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Arquivo")
		}
		if err == nil && cliente == nil {
			cliente = unicoClientePorTelefone(ctx, tx, contato)
		}
		return err
	})
	return cliente, err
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

// RemoverArquivoDaConversa tira o arquivo guardado de uma mensagem a pedido de uma pessoa (conversas.responder); a mensagem fica.
func (s *Service) RemoverArquivoDaConversa(ctx context.Context, conversa, msg uuid.UUID) error {
	if err := perms.Require(ctx, PermConversasResponder); err != nil {
		return err
	}
	var apagados []arquivoRemovido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var tamanho int64
		err := tx.QueryRow(ctx, `SELECT a.tamanho FROM msg_conversa_msgs m JOIN anexos a ON a.entidade = $3 AND a.entidade_id = m.id
			WHERE m.id = $2 AND m.conversa_id = $1 FOR UPDATE`, conversa, msg, EntidadeMidia).Scan(&tamanho)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Arquivo")
		}
		if err != nil {
			return err
		}
		if apagados, err = apagarArquivosTx(ctx, tx, []uuid.UUID{msg}); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "conversa_mensagem", msg, "arquivo_apagado", map[string]any{"conversa_id": conversa, "tamanho": tamanho})
	})
	if err != nil {
		return err
	}
	for _, a := range apagados {
		storage.Remover(context.WithoutCancel(ctx), s.Arquivos, a.chave, "mensageria.midia.apagar")
	}
	return nil
}

type arquivoRemovido struct {
	msg     uuid.UUID
	chave   string
	tamanho int64
}

// apagarArquivosTx tira o arquivo das mensagens, na transação de quem chama: o anexo sai, a chave vai para a fila de remoção (que a
// varredura diária cumpre e repete se falhar) e a mensagem fica como «apagada». Devolve o que de fato saiu agora.
func apagarArquivosTx(ctx context.Context, tx pgx.Tx, msgs []uuid.UUID) ([]arquivoRemovido, error) {
	rows, err := tx.Query(ctx, `WITH a AS (DELETE FROM anexos WHERE entidade = $1 AND entidade_id = ANY($2) RETURNING entidade_id, storage_key, tamanho),
		f AS (INSERT INTO arquivos_remocao_pendente (id, storage_key, origem) SELECT gen_random_uuid(), storage_key, $1 FROM a ON CONFLICT DO NOTHING)
		SELECT entidade_id, storage_key, tamanho FROM a`, EntidadeMidia, msgs)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (arquivoRemovido, error) {
		var a arquivoRemovido
		return a, r.Scan(&a.msg, &a.chave, &a.tamanho)
	})
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE msg_conversa_msgs SET midia_estado = 'apagada' WHERE id = ANY($1)`, msgs)
	return out, err
}

// removerDepois limpa o armazenamento fora do pedido e tira da fila o que saiu; o que falhar fica na fila para a varredura diária.
func (s *Service) removerDepois(ctx context.Context, chaves []string) {
	if s.Arquivos == nil || len(chaves) == 0 {
		return
	}
	ctx = context.WithoutCancel(ctx)
	jobs.Go(ctx, "mensageria: remover os arquivos excluídos", func() {
		eventos.ApagarPendentes(ctx, s.db, s.Arquivos, chaves)
	})
}

// ApagarMidiaDasConversas tira os arquivos das mensagens das conversas do filtro (cond sobre msg_conversas c) na transação de quem
// chama e devolve as chaves para apagar do armazenamento depois. Quem chama é a anonimização do titular.
func ApagarMidiaDasConversas(ctx context.Context, tx pgx.Tx, cond string, args ...any) ([]string, error) {
	// x:ok sql: cond é literal de quem chama; os valores vão em args
	alvo := `SELECT m.id FROM msg_conversa_msgs m JOIN msg_conversas c ON c.id = m.conversa_id WHERE (` + cond + `) AND m.midia_estado <> ''`
	// primeiro a marca: ela espera o download que está gravando e impede o que ainda vai gravar; depois o anexo sai
	// x:ok sql: alvo é o texto acima (cond literal de quem chama); a entidade é constante e os valores vão em args
	if _, err := tx.Exec(ctx, `UPDATE msg_conversa_msgs SET midia_estado = 'apagada', midia_ref = '', midia_nome = '', midia_categoria = '', midia_proxima = NULL WHERE id IN (`+alvo+`)`, args...); err != nil {
		return nil, err
	}
	// x:ok sql: alvo é o texto acima (cond literal de quem chama); a entidade é constante e os valores vão em args
	rows, err := tx.Query(ctx, `DELETE FROM anexos WHERE entidade = '`+EntidadeMidia+`' AND entidade_id IN (`+alvo+`) RETURNING storage_key`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// RotinaRetencao registra a retenção dos arquivos recebidos no registro comum (platform/retencao).
func (s *Service) RotinaRetencao() retencao.Rotina {
	return retencao.Rotina{Nome: "conversas-arquivos", Tabelas: []string{"anexos", "msg_conversa_msgs"},
		Regra:     "arquivos recebidos nas conversas há mais de 180 dias (o texto da conversa é mantido)",
		Intervalo: 6 * time.Hour, Atraso: 5 * time.Minute,
		Executar: func(ctx context.Context) (int64, error) {
			n, err := s.LimparMidias(ctx)
			return int64(n), err
		}}
}

// LimparMidias apaga os arquivos recebidos há mais de RetencaoMidia: a linha do anexo sai e a chave vai para a fila de remoção, que a
// varredura diária cumpre (e repete se falhar). Devolve quantos saíram.
func (s *Service) LimparMidias(ctx context.Context) (int, error) {
	corte := s.agora().Add(-RetencaoMidia)
	n := 0
	err := jobs.PorEmpresa(ctx, s.db.Sys, `SELECT id FROM tenants WHERE $1::timestamptz IS NOT NULL`, corte, "mensageria: arquivos antigos", "WhatsApp", func(tctx context.Context) error {
		return s.db.Tx(tctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(tctx, `SELECT id FROM msg_conversa_msgs WHERE midia_estado = 'guardada' AND criado_em < $1 LIMIT $2 FOR UPDATE SKIP LOCKED`, corte, lotesDeMidia)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			if err != nil || len(ids) == 0 {
				return err
			}
			if _, err := apagarArquivosTx(tctx, tx, ids); err != nil {
				return err
			}
			n += len(ids)
			return nil
		})
	})
	return n, err
}
