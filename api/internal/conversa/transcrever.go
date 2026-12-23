package conversa

import (
	"bytes"
	"context"
	"encoding/binary"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/perms"
)

const (
	maxAudioBytes     = 4 << 20 // ~2 min de WAV 16 kHz mono; o app limita a 60 s
	maxAudioMs        = 60_000
	minAudioMs        = 300
	transcricoesMin   = 10
	custoSegundoMicro = 40 // US$ 0,116/h ≈ 32 µUSD/s; arredondado para cima
	// maxBytesPorSegundo é o mais que um áudio de voz plausível pesa por segundo declarado (WAV 48 kHz estéreo 16 bits = 192 KB/s);
	// acima disso a duração informada é mentira e o custo cobrado ficaria abaixo do que o provedor cobra.
	maxBytesPorSegundo = 192_000
	folgaCabecalho     = 16 << 10
)

// tipoDoAudio reconhece o formato pelos primeiros bytes (WebM, Ogg, MP4/M4A, WAV, MP3) e devolve o tipo canônico; o cabeçalho
// Content-Type do cliente não vale. Vazio = formato não aceito.
func tipoDoAudio(b []byte) string {
	switch {
	case len(b) >= 4 && bytes.Equal(b[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return "audio/webm"
	case len(b) >= 4 && string(b[:4]) == "OggS":
		return "audio/ogg"
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		return "audio/mp4"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WAVE":
		return "audio/wav"
	case len(b) >= 3 && string(b[:3]) == "ID3", len(b) >= 2 && b[0] == 0xFF && b[1]&0xE0 == 0xE0:
		return "audio/mpeg"
	}
	return ""
}

// maxBytesPorSegundoDe é o teto realista de bytes por segundo para o formato: áudio comprimido (Opus, AAC, WebM) não passa de
// 128 kbps em voz; MP3 até 320 kbps; só o WAV chega ao teto bruto. Um arquivo de 4 MB não passa por 22 s.
func maxBytesPorSegundoDe(tipo string) int {
	switch tipo {
	case "audio/ogg", "audio/webm", "audio/mp4":
		return 16_000
	case "audio/mpeg":
		return 40_000
	}
	return maxBytesPorSegundo
}

// duracaoOgg lê a duração de um Ogg/Opus pela posição de grânulo da última página (48 kHz). 0 = não é Ogg ou não deu para ler.
func duracaoOgg(b []byte) int {
	if tipoDoAudio(b) != "audio/ogg" {
		return 0
	}
	i := bytes.LastIndex(b, []byte("OggS"))
	if i < 0 || len(b) < i+14 {
		return 0
	}
	g := int64(binary.LittleEndian.Uint64(b[i+6 : i+14]))
	if g <= 0 {
		return 0
	}
	return int((g + 47_999) / 48_000)
}

type TranscricaoOutput struct {
	Texto    string `json:"texto"`
	Provedor string `json:"provedor"`
	Segundos int    `json:"segundos"`
}

// Transcrever converte um áudio curto em texto para os aparelhos sem reconhecimento de voz no navegador. O áudio fica só na memória
// desta requisição (nunca vai a disco nem ao banco); o custo entra no teto diário de IA da empresa.
func (s *Service) Transcrever(ctx context.Context, audio []byte, _ string, duracaoMs int) (TranscricaoOutput, error) {
	if err := perms.Require(ctx, "ia.usar"); err != nil {
		return TranscricaoOutput{}, err
	}
	return s.transcreverAudio(ctx, audio, duracaoMs)
}

// transcreverAudio é o miolo único da transcrição no servidor (a Conversa e a Visita ditada, CRM-G08): confere formato, tamanho e
// duração, reserva o custo no teto diário de IA da empresa (e o limite por minuto da pessoa), transcreve e acerta o gasto. A permissão
// é conferida por quem chama, ANTES de entrar aqui.
func (s *Service) transcreverAudio(ctx context.Context, audio []byte, duracaoMs int) (TranscricaoOutput, error) {
	pr, err := s.principal(ctx)
	if err != nil {
		return TranscricaoOutput{}, err
	}
	if err := acesso.ExigirCanalIA(ctx, acesso.CanalIAVoz); err != nil {
		return TranscricaoOutput{}, err
	}
	if s.stt == nil {
		return TranscricaoOutput{}, apperr.ConflictCode("stt_desligado", "A transcrição de voz no servidor não está ligada. Digite o pedido.")
	}
	if len(audio) == 0 || len(audio) > maxAudioBytes {
		return TranscricaoOutput{}, apperr.InvalidMsg("O áudio precisa ter até 4 MB.")
	}
	if duracaoMs < minAudioMs || duracaoMs > maxAudioMs {
		return TranscricaoOutput{}, apperr.InvalidMsg("O áudio precisa durar entre 0,3 e 60 segundos.")
	}
	tipo := tipoDoAudio(audio)
	if tipo == "" {
		return TranscricaoOutput{}, apperr.InvalidMsg("Formato de áudio não aceito. Use WebM, Ogg, MP4, WAV ou MP3.")
	}
	seg := (duracaoMs + 999) / 1000
	// A duração cobrada é a MAIOR entre a declarada e a que o próprio arquivo diz (Ogg/Opus): declarar 1 s para um áudio longo não
	// reduz o gasto no teto.
	if d := duracaoOgg(audio); d > seg {
		seg = d
	}
	if seg > maxAudioMs/1000 {
		return TranscricaoOutput{}, apperr.InvalidMsg("O áudio precisa durar entre 0,3 e 60 segundos.")
	}
	if len(audio) > seg*maxBytesPorSegundoDe(tipo)+folgaCabecalho {
		return TranscricaoOutput{}, apperr.InvalidMsg("O tamanho do áudio não bate com a duração informada.")
	}
	custo := int64(seg) * s.custoSegundo()
	// Contar e reservar numa trava só por pessoa: duas requisições juntas não passam do limite por minuto.
	res, err := s.reservarVoz(ctx, pr.UserID, seg, custo)
	if err != nil {
		return TranscricaoOutput{}, err
	}
	texto, err := s.stt.Transcrever(ctx, audio, tipo)
	if err != nil {
		_ = s.ledger.Cancelar(context.WithoutCancel(ctx), res)
		return TranscricaoOutput{}, apperr.Conflict("Não consegui transcrever o áudio. Tente de novo ou digite.")
	}
	_ = s.ledger.Liquidar(context.WithoutCancel(ctx), res, iagasto.Consumo{Provedor: s.stt.Nome(), Modelo: s.stt.Nome(), SegundosAudio: seg, CustoFixo: custo})
	if r := []rune(texto); len(r) > 500 {
		texto = string(r[:500])
	}
	return TranscricaoOutput{Texto: texto, Provedor: s.stt.Nome(), Segundos: seg}, nil
}

// custoSegundo é o custo por segundo de áudio do provedor ligado (o simulado e quem não informa usam o padrão).
func (s *Service) custoSegundo() int64 {
	if c, ok := s.stt.(ComCusto); ok && c.CustoSegundoMicro() > 0 {
		return c.CustoSegundoMicro()
	}
	return custoSegundoMicro
}

// reservarVoz confere o limite por minuto e reserva o gasto sob a trava da pessoa (a reserva é a linha que o próximo contador vê).
func (s *Service) reservarVoz(ctx context.Context, usuario uuid.UUID, seg int, custo int64) (iagasto.Reserva, error) {
	defer s.travar(usuario)()
	var n int
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM ia_gastos WHERE usuario_id = $1 AND origem = 'voz' AND created_at > now() - interval '1 minute'`, usuario).Scan(&n)
	}); err != nil {
		return iagasto.Reserva{}, err
	}
	if n >= transcricoesMin {
		return iagasto.Reserva{}, apperr.TooManyRequests("Muitas transcrições seguidas. Espere um minuto.", time.Minute)
	}
	return s.ledger.Reservar(ctx, iagasto.Pedido{Origem: iagasto.OrigemVoz, Modelo: s.stt.Nome(), SegundosAudio: seg, CustoFixo: custo})
}
