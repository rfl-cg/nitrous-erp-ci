package notas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"nitrous/api/internal/platform/acesso"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/beevik/etree"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- Emissão (autorização na SEFAZ) ----------
//
// A autorização nunca acontece dentro de uma transação aberta e nunca é repetida às cegas:
//  1. reservarEmissao: com a linha da nota travada, valida, grava chave e cNF, marca "transmitindo" e "emissão incerta" e fecha a transação.
//     Duas emissões simultâneas da mesma nota disputam essa linha: a segunda encontra o bloqueio e é recusada.
//  2. a chamada ao emissor (rede) roda sem transação; o contexto não é cancelado se o cliente HTTP desistir.
//  3. concluirEmissao grava o resultado (autorizada, denegada ou rejeitada) e libera o bloqueio.
// Se a resposta se perde (timeout, queda do servidor), a nota fica "incerta": a próxima emissão consulta a chave na SEFAZ antes de enviar de novo.

type preparoEmissao struct {
	normalTransmitida bool
	reservadoEm       time.Time // identifica a reserva que pode trocar a chave normal por offline
	modelo            int
	nota              NotaFiscal
	cfg               FiscalConfig
	fn                fiscal.Nota
	emissor           fiscal.Emissor
	chave, cnf        string
	consultarAntes    bool
	recibo            string // nRec do lote enviado (cStat 103/105), quando há
	xmlAssinado       []byte // XML assinado na reserva; remonta o nfeProc sem assinar de novo
	causaContingencia string // por que a NFC-e foi para contingência (só para o histórico da nota; não vai no XML)
}

// ResultadoEmissao é o resultado de uma nota dentro de "Emitir selecionadas".
type ResultadoEmissao struct {
	ID     uuid.UUID `json:"id"`
	Modelo int       `json:"modelo"`
	Numero int64     `json:"numero"`
	Status string    `json:"status" doc:"Situação depois da tentativa"`
	Motivo string    `json:"motivo" doc:"Retorno da SEFAZ (autorização, rejeição ou denegação)"`
	Erro   string    `json:"erro" doc:"O que impediu o envio; a nota continua como estava"`
}

func (s *Service) reservarEmissao(ctx context.Context, modelo int, id uuid.UUID) (preparoEmissao, error) {
	var p preparoEmissao
	p.modelo = modelo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var status string
		var incerta bool
		var desde *time.Time
		var cnfAntigo, chaveAntiga, reciboAntigo, xmlAntigo *string
		var substituta *uuid.UUID
		if modelo == NFe { // o documento de origem antes das notas: dois envios da mesma operação passam um de cada vez
			if err := travarOrigem(ctx, tx, id); err != nil {
				return err
			}
		}
		err := tx.QueryRow(ctx, `SELECT status, emissao_incerta, transmitindo_desde, cnf, chave, recibo, xml_enviado, normal_enviada_em IS NOT NULL, contingencia_substituta_id FROM notas_fiscais WHERE id = $1 AND modelo = $2 AND deleted_at IS NULL FOR UPDATE`, id, modelo).Scan(
			&status, &incerta, &desde, &cnfAntigo, &chaveAntiga, &reciboAntigo, &xmlAntigo, &p.normalTransmitida, &substituta)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Nota fiscal")
		}
		if err != nil {
			return err
		}
		if substituta != nil {
			return apperr.Conflict("Esta tentativa normal foi substituída por contingência. Consulte-a para conciliar; não a transmita novamente.")
		}
		if status != "rascunho" && status != "rejeitada" {
			return apperr.Conflict("Esta nota não pode ser emitida: ela está " + nomeStatus(status) + ".")
		}
		if desde != nil && time.Since(*desde) < tempoEnvio {
			return apperr.Conflict("Esta nota já está sendo enviada à SEFAZ. Aguarde o resultado.")
		}
		nota, err := s.lerNota(ctx, tx, id, modelo)
		if err != nil {
			return err
		}
		if modelo == NFe {
			if err := conferirCadeia(ctx, tx, id, nota.FormaEmissao == 1); err != nil {
				return err
			}
		}
		if err := conferirAlcadaENumero(ctx, tx, modelo, nota); err != nil {
			return err
		}
		// Contingência já preparada (NFC-e offline ou servidor reserva): o documento é o guardado, não se monta de novo.
		contingencia := nota.FormaEmissao == 9 || ehSVC(nota.FormaEmissao)
		if ehSVC(nota.FormaEmissao) {
			ligada, err := svcLigada(ctx, tx)
			if err != nil {
				return err
			}
			if !ligada {
				return apperr.Conflict(msgSVCDesligada + " Enquanto isso, use «Consultar» na nota.")
			}
		}
		if err := nota.ValidarEmissao(); err != nil && !contingencia {
			return err
		}
		// A data de emissão é a do envio: um rascunho parado por dias sairia com dhEmi antiga (rejeições 704 e 228).
		// Numa nova tentativa de envio incerto a data fica a mesma, para a chave e a assinatura não mudarem.
		agora := s.agoraDaEmissao()
		if !incerta && nota.FormaEmissao != 9 {
			nota.Emissao = agora
		}
		cfg, err := lerConfig(ctx, tx, nota.LojaID, false)
		if err != nil {
			return err
		}
		ambiente := cfg.NFe.Ambiente
		if modelo == NFCe {
			ambiente = cfg.NFCe.Ambiente
		}
		// A contingência mantém o ambiente do snapshot (abaixo): a loja pode ter mudado de ambiente enquanto estava offline.
		if nota.FormaEmissao != 9 {
			if err := conferirAmbiente(nota, ambiente); err != nil {
				return err
			}
			ambiente = nota.Ambiente
		}
		cnf := ""
		if (incerta || nota.FormaEmissao == 9) && cnfAntigo != nil && len(*cnfAntigo) == 8 {
			cnf = *cnfAntigo
		}
		nf, probs := s.paraNotaFiscal(ctx, nota, cfg, ambiente, cnf, agora)
		// Rascunho calculado em 2026 e enviado em 2027: o que fica gravado (e sai nos relatórios) é o que o XML leva.
		if !incerta && !contingencia && fiscal.PISCOFINSExtinto(nf.Emissao) {
			if err := gravarSemPISCOFINS(ctx, tx, &nota); err != nil {
				return err
			}
		}
		if !incerta { // o envio incerto já saiu com o recurso ligado: a nova tentativa manda o mesmo documento
			probs.exigirTransporteLigado(nota, cfg)
			probs.exigirVolumeValido(nota)
		}
		if len(probs.lista) > 0 && !contingencia {
			return probs.erro("A nota não pode ser emitida. ")
		}
		if !contingencia {
			envio := &nota.Emissao
			if incerta { // na nova tentativa de envio incerto a hora é a da primeira, que já passou por aqui
				envio = nil
			}
			if err := prevalidar(nota, cfg.UF, envio); err != nil {
				return err
			}
		}
		if contingencia {
			var snapshot []byte
			if err := tx.QueryRow(ctx, `SELECT contingencia_nota FROM notas_fiscais WHERE id=$1`, id).Scan(&snapshot); err != nil {
				return err
			}
			if err := json.Unmarshal(snapshot, &nf); err != nil {
				return err
			}
			ambiente = int(nf.Ambiente)
			cfg.UF = nf.UF
		}
		chave, cn, err := sefaz.GerarChave(nf)
		if err != nil {
			return apperr.InvalidMsg("Não foi possível montar a chave de acesso: " + err.Error() + ".")
		}
		nf.CodigoNumerico = cn
		em, err := s.emissorDaNota(ctx, tx, cfg, modelo, ambiente, nota.FormaEmissao)
		if err != nil {
			return err
		}
		// O XML assinado fica guardado: se a resposta se perder, o nfeProc é remontado a partir dele.
		retomada := incerta && chaveAntiga != nil && *chaveAntiga == chave
		var assinado []byte
		if (retomada || nota.FormaEmissao == 9) && xmlAntigo != nil && *xmlAntigo != "" {
			assinado = []byte(*xmlAntigo)
		} else {
			// Ensaio antes de reservar: o que o XML recusar (ou a assinatura) volta como 422 e a nota continua editável;
			// depois de reservada, a nota ficaria com envio incerto e presa. Vale também para a contingência ainda sem XML:
			// o documento offline nasce em prepararContingencia, então ali o resultado só serve de ensaio e não é guardado.
			b, err := assinarOuGerar(ctx, em, nf)
			if err != nil {
				return err
			}
			if nota.FormaEmissao != 9 {
				assinado = b
			}
		}
		var xmlGravar *string
		if len(assinado) > 0 {
			x := string(assinado)
			xmlGravar = &x
		}
		if err := tx.QueryRow(ctx, `UPDATE notas_fiscais SET status=CASE WHEN forma_emissao=9 THEN 'rascunho' ELSE status END, transmitindo_desde = clock_timestamp(), emissao_incerta = true, cnf = $2, chave = $3, ambiente = $4, emissao = $5, xml_enviado = $6,
				recibo = CASE WHEN $7::boolean THEN recibo ELSE NULL END, updated_at = now() WHERE id = $1 RETURNING transmitindo_desde`,
			id, cn, chave, ambiente, nota.Emissao, xmlGravar, incerta).Scan(&p.reservadoEm); err != nil {
			return db.ConflitoEmCampo(err, "chave", "Já existe uma nota com esta chave de acesso.")
		}
		if err := audit.Log(ctx, tx, "nota_fiscal", id, "enviada_sefaz", map[string]any{"numero": nota.Numero, "ambiente": ambiente, "chave": chave}); err != nil {
			return err
		}
		p.nota, p.cfg, p.fn, p.emissor, p.chave, p.cnf, p.xmlAssinado = nota, cfg, nf, em, chave, cn, assinado
		p.consultarAntes = retomada
		if retomada && reciboAntigo != nil && nf.TipoEmissao != 7 { // a SVC-RS não tem consulta de recibo: vale a chave
			p.recibo = *reciboAntigo
		}
		return nil
	})
	return p, err
}

func nomeStatus(s string) string {
	switch s {
	case "autorizada":
		return "autorizada"
	case "cancelada":
		return "cancelada"
	case "denegada":
		return "denegada"
	case "inutilizada":
		return "inutilizada"
	}
	return s
}

// Emitir assina e envia a nota à SEFAZ. O resultado fiscal (autorizada, rejeitada ou denegada) volta na própria nota;
// erros de validação antes do envio e falhas de comunicação voltam como erro e deixam a nota como estava.
func (s *Service) Emitir(ctx context.Context, modelo int, id uuid.UUID) (NotaFiscal, error) {
	if err := modeloValido(modelo); err != nil {
		return NotaFiscal{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.emitir"); err != nil {
		return NotaFiscal{}, err
	}
	if modelo == NFe {
		s.conferirAntecessoras(context.WithoutCancel(ctx), id, false)
	}
	p, err := s.reservarEmissao(ctx, modelo, id)
	if err != nil {
		return NotaFiscal{}, err
	}
	n, err := s.transmitir(ctx, id, p)
	if err == nil && modelo == NFCe && p.fn.TipoEmissao != 9 && n.Status == "autorizada" {
		s.reenviarContingencias(context.WithoutCancel(ctx))
	}
	return n, err
}

// Sondagem de status antes da NFC-e. Uma conexão fria com a SEFAZ (TLS novo, DNS, certificado) pode passar de 4 s e mandar a
// nota para contingência sem necessidade (X-54, RDM 30/11/2026: 4,27 s na sondagem; o envio logo depois levou 1 s). A primeira
// tentativa tem 8 s; se ela estourar o tempo, uma segunda, com a conexão já aquecida, tem mais 4 s: o caixa espera no máximo ~12 s.
// São variáveis (e não constantes) só para o teste encurtá-las.
var (
	sondagemTempo1 = 8 * time.Second
	sondagemTempo2 = 4 * time.Second
)

// erroDeTempo diz se a falha foi só falta de resposta a tempo (vale tentar de novo), e não recusa da rede ou da SEFAZ.
func erroDeTempo(err error) bool {
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}

// sondarStatus devolve se o serviço está fora (erro, 108 ou 109) e, nesse caso, um motivo curto para o histórico.
func (s *Service) sondarStatus(ctx context.Context, p preparoEmissao) (fora bool, causa string) {
	inicio := time.Now()
	var status fiscal.Retorno
	var err error
	tentativas := 0
	for _, limite := range []time.Duration{sondagemTempo1, sondagemTempo2} {
		tentativas++
		probe, stop := context.WithTimeout(ctx, limite)
		status, err = p.emissor.StatusServico(probe)
		stop()
		if err == nil || !erroDeTempo(err) {
			break
		}
	}
	dur := time.Since(inicio)
	switch {
	case err != nil:
		causa = fmt.Sprintf("sondagem de status falhou após %s em %.1f s: %s", texto.Plural(tentativas, "tentativa", "tentativas"), dur.Seconds(), err.Error())
	case status.CStat == 108 || status.CStat == 109:
		causa = fmt.Sprintf("serviço indisponível (cStat %d)", status.CStat)
	default:
		if tentativas > 1 {
			slog.InfoContext(ctx, "sondagem de status da "+nomeModelo(p.modelo)+" respondeu na segunda tentativa", "loja_detalhe", p.nota.LojaID, "uf", p.fn.UF, "modelo", p.modelo, "duracao_ms", dur.Milliseconds())
		}
		return false, ""
	}
	causa = texto.LimitarBytes(causa, 300)
	mensagem := "NFC-e vai para contingência: serviço de status indisponível"
	if p.modelo == NFe {
		mensagem = "NF-e: serviço de status da SEFAZ indisponível"
	}
	slog.WarnContext(ctx, mensagem, "loja_detalhe", p.nota.LojaID, "uf", p.fn.UF, "modelo", p.modelo, "tentativas", tentativas, "duracao_ms", dur.Milliseconds(), "cstat", status.CStat, "erro", err)
	return true, causa
}

func (s *Service) transmitir(ctx context.Context, id uuid.UUID, p preparoEmissao) (NotaFiscal, error) {
	// A resposta da SEFAZ precisa ser gravada mesmo que quem pediu desista da requisição.
	bg := context.WithoutCancel(ctx)
	cctx, cancel := context.WithTimeout(bg, 90*time.Second)
	defer cancel()
	if p.fn.TipoEmissao == 9 && len(p.xmlAssinado) == 0 {
		return s.prepararContingencia(bg, id, p)
	}
	if p.consultarAntes {
		r, achou, err := s.confirmarPendente(cctx, &p)
		if err != nil {
			return NotaFiscal{}, s.falhaEnvio(bg, id, "consulta", err, p.reservadoEm)
		}
		if achou {
			return s.resolverRetorno(cctx, bg, id, p, r, true)
		}
	}
	if p.modelo == NFCe && p.fn.TipoEmissao != 9 {
		// Num lote de vendas o resultado da sondagem vale por alguns instantes para a loja (não sonda antes de cada NFC-e).
		fora, cacheado := statusDoLote(ctx, p.nota.LojaID, p.modelo)
		if !cacheado {
			var causa string
			fora, causa = s.sondarStatus(bg, p)
			p.causaContingencia = causa
			guardarStatusDoLote(ctx, p.nota.LojaID, p.modelo, fora)
		}
		if fora {
			if p.causaContingencia == "" {
				p.causaContingencia = "sondagem recente indicou o serviço indisponível"
			}
			return s.prepararContingencia(bg, id, p)
		}
	}
	if p.modelo == NFCe && p.fn.TipoEmissao == 1 {
		err := s.db.Tx(bg, func(tx pgx.Tx) error {
			tag, err := tx.Exec(bg, `UPDATE notas_fiscais SET normal_enviada_em=coalesce(normal_enviada_em,clock_timestamp()) WHERE id=$1 AND transmitindo_desde=$2 AND contingencia_substituta_id IS NULL`, id, p.reservadoEm)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return apperr.Conflict("A reserva de envio mudou. Consulte a nota.")
			}
			return nil
		})
		if err != nil {
			return NotaFiscal{}, err
		}
		p.normalTransmitida = true
	}
	var r fiscal.Retorno
	var err error
	if em, ok := p.emissor.(interface {
		AutorizarXML(context.Context, fiscal.Nota, []byte, string) (fiscal.Retorno, error)
	}); ok && p.fn.TipoEmissao == 9 && len(p.xmlAssinado) > 0 {
		r, err = em.AutorizarXML(cctx, p.fn, p.xmlAssinado, p.chave)
	} else {
		r, err = p.emissor.Autorizar(cctx, p.fn)
	}
	if err != nil {
		if p.modelo == NFCe && p.fn.TipoEmissao != 9 {
			// Um envio normal pode ter sido autorizado: somente a resposta 217 permite trocar a chave.
			r, achou, consultaErr := s.confirmarPendente(cctx, &p)
			if consultaErr == nil {
				if achou {
					return s.resolverRetorno(cctx, bg, id, p, r, true)
				}
				p.causaContingencia = "envio falhou e a consulta não achou a nota: " + err.Error()
				return s.prepararContingencia(bg, id, p)
			}
		}
		return NotaFiscal{}, s.falhaEnvio(bg, id, "envio", err, p.reservadoEm)
	}
	return s.resolverRetorno(cctx, bg, id, p, r, false)
}

// respostaIncerta diz se o retorno NÃO é o resultado da nota: erro do lote ou do serviço, lote ainda em processamento ou duplicidade.
// Nesses casos a nota pode estar autorizada na SEFAZ, e por isso nunca vira "rejeitada": fica aguardando confirmação.
func respostaIncerta(r fiscal.Retorno) bool {
	switch r.CStat {
	case 103, 104, 105, 106, 108, 109, 204, 539, 999:
		return true
	}
	return false
}

var (
	reRecibo      = regexp.MustCompile(`<nRec>(\d{15})</nRec>`)
	reChaveMotivo = regexp.MustCompile(`(?i)chNFe:\s*(\d{44})`)
	// reChaveSolta acha chaves de 44 caracteres soltas no texto (SEFAZ-BA: "... Chave de Acesso. <chave da SEFAZ> diferente de <nossa>").
	// Letras só nas posições do CNPJ (CNPJ alfanumérico); a validação completa fica com ValidarChave.
	reChaveSolta = regexp.MustCompile(`\b(\d{6}[0-9A-Z]{14}\d{24})\b`)
)

// chaveDoMotivo539 devolve a chave que a SEFAZ diz ter para a numeração, lida do motivo do 539: o formato "chNFe:<chave>" ou uma chave
// solta (SEFAZ-BA). A solta só vale se for válida (dígito verificador), diferente da nossa e com o mesmo CNPJ, modelo, série e número.
// Vazio quando o motivo não traz chave aproveitável.
func chaveDoMotivo539(motivo, nossa string) string {
	// "chNFe:<chave>" é a SEFAZ dizendo qual chave tem: vale como antes, sem outra conferência.
	if m := reChaveMotivo.FindStringSubmatch(motivo); m != nil && m[1] != nossa {
		return m[1]
	}
	candidatas := []string{}
	for _, m := range reChaveSolta.FindAllStringSubmatch(strings.ToUpper(motivo), -1) {
		candidatas = append(candidatas, m[1])
	}
	for _, k := range candidatas {
		if k == nossa || fiscal.ValidarChave(k) != nil {
			continue
		}
		if len(nossa) == 44 && k[6:34] != nossa[6:34] {
			continue
		}
		return k
	}
	return ""
}

// chaveAnteriorANota diz se o ano-mês da chave (posições 3 a 6) é anterior ao mês em que a nota foi criada (com folga de dois dias para
// fuso e virada de mês): uma chave assim não pode ter saído do Nitrous para esta nota, então não há o que conciliar nem adotar.
func chaveAnteriorANota(chave string, n NotaFiscal) bool {
	if len(chave) != 44 || n.CriadoEm.IsZero() {
		return false
	}
	return chave[2:6] < n.CriadoEm.Add(-48*time.Hour).In(brt).Format("0601")
}

// podeLiberarNumero539: a rejeição definitiva do 539 sem chave vale para a emissão normal. A NFC-e offline (tpEmis 9) já foi entregue
// com a chave dela e a tentativa normal substituída tem conciliação própria: as duas seguem o caminho de antes (aguardar).
func podeLiberarNumero539(n NotaFiscal, tpEmis int) bool {
	return tpEmis != 9 && n.FormaEmissao != 9 && n.SubstitutaID == nil
}

// parada539SemChave diz se a nota ficou aguardando depois de um 539 sem chave aproveitável: incerta, com cstat 539, sem divergência
// registrada, sem envio em andamento e sem uma chave plausível (do período da nota) no motivo guardado. Só ela se libera com o 217.
func parada539SemChave(n NotaFiscal) bool {
	if !n.EmissaoIncerta || n.Transmitindo || n.CStat == nil || *n.CStat != 539 || n.Divergencia != nil ||
		(n.Status != "rascunho" && n.Status != "rejeitada") || !podeLiberarNumero539(n, n.FormaEmissao) {
		return false
	}
	outra := chaveDoMotivo539(n.Motivo, n.Chave)
	return outra == "" || chaveAnteriorANota(outra, n)
}

// msgNumeroEmUso é a orientação de quando a SEFAZ já tem a numeração com outra chave que não é desta nota.
const msgNumeroEmUso = "Este número já foi usado em outro sistema nesta série. Ajuste a numeração ou use uma série nova."

// numeroUsadoNaSefaz encerra a nota cujo envio voltou 539 e cuja chave a SEFAZ confirmou não ter (217): esta chave foi recusada e a
// numeração pertence a outra chave (em geral, de outro sistema). A nota vira "rejeitada" (editável), sem chave nem XML, e recebe o
// próximo número livre; o número antigo fica marcado como consumido (numeroConsumido) para nunca mais ser oferecido.
// desde: a reserva de envio (transmissão); nil quando vem da consulta (a nota não pode estar transmitindo).
// chaveConsultada: a chave que a SEFAZ disse não ter (217). A nota só muda se ainda estiver incerta com essa chave (e, na consulta,
// parada no 539): uma consulta ou desistência atrasada não renumera a nota que um envio concorrente já resolveu.
func (s *Service) numeroUsadoNaSefaz(bg context.Context, id uuid.UUID, modelo, ambiente int, desde *time.Time, chaveConsultada, chaveSefaz string, ausentes []string, r fiscal.Retorno) (NotaFiscal, error) {
	bg = context.WithoutCancel(bg)
	var out NotaFiscal
	err := s.db.Tx(bg, func(tx pgx.Tx) error {
		var loja uuid.UUID
		var serie int
		var numero int64
		var chave *string
		err := tx.QueryRow(bg, `SELECT loja_id, serie, numero, chave FROM notas_fiscais WHERE id = $1 AND modelo = $2 AND deleted_at IS NULL AND status IN ('rascunho', 'rejeitada')
			AND emissao_incerta AND chave = $5 AND ($3::timestamptz IS NOT NULL OR cstat = 539)
			AND (transmitindo_desde IS NOT DISTINCT FROM $3::timestamptz OR ($3::timestamptz IS NULL AND transmitindo_desde < now() - $4 * interval '1 second')) FOR UPDATE`,
			id, modelo, desde, int(tempoEnvio.Seconds()), chaveConsultada).Scan(&loja, &serie, &numero, &chave)
		if err == pgx.ErrNoRows {
			return apperr.Conflict("A nota mudou de situação durante o envio. Consulte a nota para ver o resultado.")
		}
		if err != nil {
			return err
		}
		// Um envio anterior desta nota, com o mesmo número e outra chave (outro cNF), pode ser o que a SEFAZ tem: o 539 seria nosso,
		// não de outro sistema. Só libera se a SEFAZ também confirmou não ter cada uma dessas chaves (ausentes, consultadas antes por
		// enviosAnterioresAusentes). Envios gravados antes da X-52 não têm a chave no evento e ficam fora (risco residual em PENDENCIAS.md).
		if ausentes == nil {
			ausentes = []string{} // NULL em ANY() anularia a checagem
		}
		var outroEnvio bool
		if err := tx.QueryRow(bg, `SELECT EXISTS (SELECT 1 FROM audit_log WHERE entidade = 'nota_fiscal' AND entidade_id = $1 AND acao = 'enviada_sefaz'
			AND dados->>'numero' = $2::bigint::text AND dados->>'ambiente' = $3::int::text AND dados->>'chave' IS NOT NULL AND dados->>'chave' <> $4
			AND NOT (dados->>'chave' = ANY($5::text[])))`,
			id, numero, ambiente, chaveConsultada, ausentes).Scan(&outroEnvio); err != nil {
			return err
		}
		if outroEnvio {
			return errEnvioAnteriorOutraChave
		}
		novo, err := numeroPara(bg, tx, modelo, loja, serie, ambiente, id, nil)
		if err != nil {
			return err
		}
		motivo := limpa(fmt.Sprintf("Rejeição 539: %s A SEFAZ já tem o nº %d da série %d com outra chave; esta nota recebeu o nº %d. Confira o último número usado em Fiscal › Impostos e certificado › Configurações antes de emitir novamente. SEFAZ: %s", msgNumeroEmUso, numero, serie, novo, r.XMotivo), 500)
		tag, err := tx.Exec(bg, `UPDATE notas_fiscais SET status = 'rejeitada', motivo = $2, cstat = 539, chave = NULL, cnf = NULL, protocolo = NULL, xml = NULL, autorizada_em = NULL, xml_enviado = NULL, recibo = NULL,
				emissao_incerta = false, transmitindo_desde = NULL, normal_enviada_em = NULL, numero = $3, ambiente = $4, `+reverterSVCSQL+`, updated_at = now() WHERE id = $1`, id, motivo, novo, ambiente)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.Conflict("A nota mudou de situação durante o envio. Consulte a nota para ver o resultado.")
		}
		doc := ""
		if chave != nil {
			doc = *chave
		}
		if err := audit.Log(bg, tx, "nota_fiscal", id, acaoNumeroEmUso, map[string]any{"chave_documento": doc, "chave_sefaz": chaveSefaz, "cstat": r.CStat, "motivo": limpa(r.XMotivo, 300),
			"loja_id": loja, "modelo": modelo, "ambiente": ambiente, "serie": serie, "numero": numero, "numero_novo": novo}); err != nil {
			return err
		}
		out, err = s.lerNota(bg, tx, id, modelo)
		return err
	})
	return out, err
}

// resultadoEnviosAnteriores é o que a consulta das outras chaves desta nota (mesmo número e ambiente) mostrou.
type resultadoEnviosAnteriores struct {
	Ausentes   []string       // chaves que a SEFAZ confirmou não ter (217) ou recusou como inválidas: não seguram o número
	Espera     bool           // consulta falhou ou a SEFAZ ainda processa (105/106...): nada a concluir agora
	Divergente string         // chave anterior que a SEFAZ tem autorizada ou denegada: a nota vai para a conciliação
	Retorno    fiscal.Retorno // resposta da SEFAZ para Divergente
}

// enviosAnterioresAusentes consulta na SEFAZ as outras chaves com que esta nota já foi enviada no mesmo número e ambiente. Autorizada
// ou denegada em outra chave: Divergente (conciliação). Falha de consulta ou 105/106/108/109: Espera. Qualquer outra resposta que não
// seja 217 (526 e outras de chave inválida) também prova que a SEFAZ não tem a chave, então ela entra em Ausentes: nada fica parado.
func (s *Service) enviosAnterioresAusentes(ctx context.Context, em fiscal.Emissor, id uuid.UUID, numero int64, ambiente int, atual string) resultadoEnviosAnteriores {
	var chaves []string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT dados->>'chave' FROM audit_log WHERE entidade = 'nota_fiscal' AND entidade_id = $1 AND acao = 'enviada_sefaz'
			AND dados->>'numero' = $2::bigint::text AND dados->>'ambiente' = $3::int::text AND dados->>'chave' IS NOT NULL AND dados->>'chave' <> $4`, id, numero, ambiente, atual)
		if err != nil {
			return err
		}
		chaves, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		return resultadoEnviosAnteriores{Espera: true}
	}
	res := resultadoEnviosAnteriores{Ausentes: []string{}}
	for _, k := range chaves {
		c, err := em.Consultar(ctx, k)
		switch {
		case err != nil:
			return resultadoEnviosAnteriores{Espera: true}
		case c.Autorizada() || c.Denegada():
			return resultadoEnviosAnteriores{Divergente: k, Retorno: c}
		case c.CStat == 101 || c.CStat == 151 || c.CStat == 155:
			// cancelada: a SEFAZ tem a chave, o número foi usado por ela; vai para a conciliação
			return resultadoEnviosAnteriores{Divergente: k, Retorno: c}
		case c.CStat == 217 || c.CStat == 526:
			// só o que prova ausência libera o número: 217 (não consta) e 526 (chave fora do prazo de consulta)
			res.Ausentes = append(res.Ausentes, k)
		default:
			// 105/106/108/109, 656 (consumo indevido), 999 e qualquer código desconhecido não provam nada: espera
			return resultadoEnviosAnteriores{Espera: true}
		}
	}
	return res
}

// errEnvioAnteriorOutraChave: a nota já foi enviada com o mesmo número e outra chave; o 539 + 217 não prova que o número é de outro sistema.
var errEnvioAnteriorOutraChave = errors.New("envio anterior desta nota com outra chave")

// acaoNumeroEmUso marca na auditoria o número que a SEFAZ já tem com outra chave (539 + 217): numeroConsumido não o oferece de novo.
const acaoNumeroEmUso = "numero_em_uso_sefaz"

func reciboDe(r fiscal.Retorno) string {
	if m := reRecibo.FindSubmatch(r.XMLResposta); m != nil {
		return string(m[1])
	}
	return ""
}

type consultaRecibo interface {
	ConsultarRecibo(context.Context, string) (fiscal.Retorno, error)
}

// confirmarPendente pergunta à SEFAZ sobre uma nota que pode já estar lá: primeiro o recibo do lote, se houver; depois a chave.
// achou=false quando a SEFAZ não conhece a nota (pode enviar).
func (s *Service) confirmarPendente(ctx context.Context, p *preparoEmissao) (fiscal.Retorno, bool, error) {
	if rc, ok := p.emissor.(consultaRecibo); ok && p.recibo != "" {
		r, err := rc.ConsultarRecibo(ctx, p.recibo)
		if err != nil {
			return r, false, err
		}
		if r.CStat != 106 { // 106: lote não localizado; segue para a consulta pela chave
			return r, true, nil
		}
	}
	r, err := p.emissor.Consultar(ctx, p.chave)
	if err != nil {
		return r, false, err
	}
	if r.CStat != 217 {
		return r, true, nil
	}
	return r, false, nil
}

// resolverRetorno decide o que fazer com a resposta da SEFAZ: concluir (autorizada, denegada ou rejeição da própria nota) ou, nos casos
// em que a nota pode estar autorizada, tentar confirmar e, se não der, deixá-la aguardando confirmação.
func (s *Service) resolverRetorno(ctx, bg context.Context, id uuid.UUID, p preparoEmissao, r fiscal.Retorno, viaConsulta bool) (NotaFiscal, error) {
	if r.Autorizada() || r.Denegada() || !respostaIncerta(r) {
		return s.concluirEmissao(bg, id, p, r, viaConsulta)
	}
	confirma := func(c fiscal.Retorno, err error) (NotaFiscal, bool) {
		if err == nil && (c.Autorizada() || c.Denegada()) {
			n, e := s.concluirEmissao(bg, id, p, c, true)
			return n, e == nil
		}
		return NotaFiscal{}, false
	}
	switch r.CStat {
	case 103, 105: // lote recebido ou em processamento: guarda o recibo e consulta uma vez
		if rec := reciboDe(r); rec != "" {
			p.recibo = rec
		}
		if rc, ok := p.emissor.(consultaRecibo); ok && p.recibo != "" {
			c, err := rc.ConsultarRecibo(ctx, p.recibo)
			if err == nil && (c.Autorizada() || c.Denegada() || !respostaIncerta(c)) {
				return s.concluirEmissao(bg, id, p, c, true)
			}
		}
	case 204: // duplicidade: a SEFAZ já tem esta chave; a consulta confirma
		if n, ok := confirma(p.emissor.Consultar(ctx, p.chave)); ok {
			return n, nil
		}
	case 539: // duplicidade com diferença na chave: o motivo (quase sempre) traz a chave que a SEFAZ já tem
		outra := chaveDoMotivo539(r.XMotivo, p.chave)
		if outra != "" && !chaveAnteriorANota(outra, p.nota) {
			c, err := p.emissor.Consultar(ctx, outra)
			if err == nil && (c.Autorizada() || c.Denegada()) {
				// A SEFAZ tem esta numeração com OUTRA chave: o documento guardado (chave p.chave) não é o que ela autorizou.
				// Juntar o XML guardado ao protocolo da outra chave daria um nfeProc inválido; a nota espera a conciliação.
				return NotaFiscal{}, s.chaveDivergente(bg, id, p.reservadoEm, p.chave, outra, c)
			}
			// A outra chave pode ser desta nota (envio anterior) e ainda não aparecer na consulta: aguarda, como antes.
			break
		}
		// Sem a outra chave (a SEFAZ-BA não manda "chNFe:") ou com uma chave de antes desta nota existir (outro sistema): a
		// consulta da NOSSA chave decide. Autorizada ou denegada conclui; 217 (não consta) confirma que esta chave foi recusada e
		// que a numeração já é de outra chave: rejeição definitiva, com outro número (X-52).
		c, err := p.emissor.Consultar(ctx, p.chave)
		if n, ok := confirma(c, err); ok {
			return n, nil
		}
		if err == nil && c.CStat == 217 && podeLiberarNumero539(p.nota, p.fn.TipoEmissao) {
			var desde *time.Time
			if !p.reservadoEm.IsZero() {
				desde = &p.reservadoEm
			}
			ant := s.enviosAnterioresAusentes(ctx, p.emissor, id, p.nota.Numero, int(p.fn.Ambiente), p.chave)
			if ant.Divergente != "" {
				// Um envio anterior desta nota é o que a SEFAZ tem: conciliação, como na outra chave do motivo.
				return NotaFiscal{}, s.chaveDivergente(bg, id, p.reservadoEm, p.chave, ant.Divergente, ant.Retorno)
			}
			if !ant.Espera {
				n, err := s.numeroUsadoNaSefaz(bg, id, p.modelo, int(p.fn.Ambiente), desde, p.chave, outra, ant.Ausentes, r)
				if !errors.Is(err, errEnvioAnteriorOutraChave) {
					return n, err
				}
			}
		}
	}
	return NotaFiscal{}, s.aguardandoConfirmacao(bg, id, r, p.recibo)
}

// avisoReservaNaoLiberada é o que se soma à mensagem de uma nota que ficou «transmitindo» quando o banco recusou a liberação da reserva
// (a reserva se recupera sozinha pelo tempo de envio, ver `tempoEnvio`). Vazio quando a gravação deu certo: a frase de hoje não muda (ROB-63).
func avisoReservaNaoLiberada(err error) string {
	if err == nil {
		return ""
	}
	return " A reserva de envio desta nota não pôde ser liberada agora; será liberada automaticamente em alguns minutos."
}

// aguardandoConfirmacao libera o bloqueio de envio e mantém a nota como está (chave, cNF e "emissão incerta"): ela pode estar autorizada.
func (s *Service) aguardandoConfirmacao(bg context.Context, id uuid.UUID, r fiscal.Retorno, recibo string) error {
	motivo := limpa(fmt.Sprintf("Aguardando confirmação da SEFAZ (cStat %d): %s", r.CStat, r.XMotivo), 500)
	errTx := s.db.TxRegistrando(bg, "fiscal.nota.aguardando_confirmacao", func(tx pgx.Tx) error {
		if _, err := tx.Exec(bg, `UPDATE notas_fiscais SET transmitindo_desde = NULL, motivo = $2, cstat = $3, recibo = COALESCE(NULLIF($4, ''), recibo), updated_at = now() WHERE id = $1`,
			id, motivo, r.CStat, recibo); err != nil {
			return err
		}
		return audit.Log(bg, tx, "nota_fiscal", id, "aguardando_confirmacao", map[string]any{"cstat": r.CStat, "motivo": limpa(r.XMotivo, 300), "recibo": recibo})
	})
	return apperr.Conflict(fmt.Sprintf("A SEFAZ ainda não confirmou o resultado desta nota (cStat %d: %s). A nota foi mantida aguardando confirmação: consulte a situação em instantes. O Nitrous não reenvia sem consultar antes, para não duplicar.", r.CStat, limpa(r.XMotivo, 200)) + avisoReservaNaoLiberada(errTx))
}

var (
	reChaveProtocolo = regexp.MustCompile(`<chNFe>(\d{44})</chNFe>`)
	reChaveDocumento = regexp.MustCompile(`<infNFe[^>]*\sId="NFe(\d{44})"`)
)

// chaveDoProtocoloDivergente devolve a chave do protocolo (chNFe) quando ela não é a do documento guardado (chave da reserva e,
// se o retorno traz o nfeProc, o Id do infNFe). Vazio quando tudo bate ou quando o retorno não informa chave.
func chaveDoProtocoloDivergente(chaveDoc string, r fiscal.Retorno) string {
	prot := ""
	for _, b := range [][]byte{r.XMLAutorizado, r.XMLResposta} {
		if m := reChaveProtocolo.FindSubmatch(b); m != nil {
			prot = string(m[1])
			break
		}
	}
	if prot == "" {
		return ""
	}
	if prot != chaveDoc {
		return prot
	}
	if m := reChaveDocumento.FindSubmatch(r.XMLAutorizado); m != nil && string(m[1]) != prot {
		return prot
	}
	return ""
}

// chaveDivergente deixa a nota aguardando conciliação: a SEFAZ autorizou (ou denegou) uma chave diferente da do documento guardado.
// A nota continua incerta, com a chave e o XML guardados, sem virar autorizada, e o cstat guardado é o 539 (duplicidade com outra chave).
// Só mexe na nota se a reserva e a situação ainda são as do envio (como falhaEnvio); a conciliação (Conciliar) resolve.
func (s *Service) chaveDivergente(bg context.Context, id uuid.UUID, reserva time.Time, chaveDoc, chaveSefaz string, r fiscal.Retorno) error {
	verbo := "autorizou"
	if r.Denegada() {
		verbo = "denegou"
	}
	motivo := limpa(fmt.Sprintf("SEFAZ %s a chave %s, diferente do documento armazenado (%s): conciliar", verbo, chaveSefaz, chaveDoc), 500)
	var desde *time.Time
	if !reserva.IsZero() {
		desde = &reserva
	}
	mudou := false
	if err := s.db.TxRegistrando(bg, "fiscal.nota.chave_divergente", func(tx pgx.Tx) error {
		tag, err := tx.Exec(bg, `UPDATE notas_fiscais SET transmitindo_desde = NULL, motivo = $2, cstat = 539, updated_at = now() WHERE id = $1 AND status IN ('rascunho', 'rejeitada') AND transmitindo_desde IS NOT DISTINCT FROM $3::timestamptz`, id, motivo, desde)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			mudou = true
			return nil
		}
		return audit.Log(bg, tx, "nota_fiscal", id, "chave_divergente", map[string]any{"chave_documento": chaveDoc, "chave_sefaz": chaveSefaz, "cstat_sefaz": r.CStat, "denegada": r.Denegada()})
	}); err != nil {
		// A falha já foi registrada (TxRegistrando). Sem a divergência gravada (cstat 539 e auditoria), «Conciliar» não tem o que conciliar:
		// a mensagem não pode prometer a nota aguardando.
		return apperr.Conflict(fmt.Sprintf("A SEFAZ %s a chave %s, diferente do documento armazenado (%s), mas não foi possível registrar a divergência na nota. Consulte a nota novamente para ver a situação.", verbo, chaveSefaz, chaveDoc))
	}
	if mudou {
		return apperr.Conflict("A nota mudou de situação durante o envio. Consulte a nota para ver o resultado.")
	}
	return apperr.Conflict(fmt.Sprintf("A SEFAZ %s a chave %s, diferente do documento armazenado (%s): conciliar. A nota foi mantida aguardando, e não deve ser emitida novamente antes disso; o Nitrous não junta o protocolo de uma chave ao documento de outra. Use \"Conciliar\" na nota para desistir desta e prosseguir com outro número.", verbo, chaveSefaz, chaveDoc))
}

// falhaEnvio libera o bloqueio, guarda a falha e mantém a marca de "emissão incerta": o envio pode ter chegado.
func (s *Service) falhaEnvio(bg context.Context, id uuid.UUID, fase string, causa error, reserva time.Time) error {
	msg := limpa(causa.Error(), 300)
	errTx := s.db.TxRegistrando(bg, "fiscal.nota.falha_envio", func(tx pgx.Tx) error {
		tag, err := tx.Exec(bg, `UPDATE notas_fiscais SET transmitindo_desde=NULL,motivo=$2,updated_at=now() WHERE id=$1 AND transmitindo_desde=$3`, id, "Sem confirma\u00e7\u00e3o da SEFAZ: "+msg, reserva)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		return audit.Log(bg, tx, "nota_fiscal", id, "falha_"+fase, map[string]any{"erro": msg})
	})
	return apperr.Conflict(msgFalhaEnvio + msg + ". A nota foi mantida: ao emitir novamente, o Nitrous consulta a SEFAZ antes de reenviar, sem duplicar." + avisoReservaNaoLiberada(errTx))
}

// msgFalhaEnvio abre o erro de comunicação com a SEFAZ (o lote de vendas reconhece o prefixo para pausar a fila).
const msgFalhaEnvio = "N\u00e3o foi poss\u00edvel concluir o envio \u00e0 SEFAZ: "

var reRecebimento = regexp.MustCompile(`<dhRecbto>([^<]+)</dhRecbto>`)

func dataRecebimento(xml []byte) time.Time {
	if m := reRecebimento.FindSubmatch(xml); m != nil {
		if t, err := time.Parse(time.RFC3339, string(m[1])); err == nil {
			return t
		}
	}
	return time.Now()
}

// remontarProc refaz o nfeProc (nota assinada + protocolo) a partir da resposta de uma consulta. Usa o XML assinado guardado na
// reserva; sem ele, assina de novo (com o mesmo cNF e a mesma data o resultado é o mesmo, pois RSA PKCS#1 v1.5 é determinístico).
func remontarProc(emissor fiscal.Emissor, nf fiscal.Nota, resposta, assinadoGuardado []byte) []byte {
	if len(resposta) == 0 {
		return nil
	}
	assinado := assinadoGuardado
	if len(assinado) == 0 {
		a, ok := emissor.(interface {
			AssinarNota(fiscal.Nota) ([]byte, string, error)
		})
		if !ok {
			return nil
		}
		var err error
		if assinado, _, err = a.AssinarNota(nf); err != nil {
			return nil
		}
	}
	nd, rd := etree.NewDocument(), etree.NewDocument()
	if nd.ReadFromBytes(assinado) != nil || rd.ReadFromBytes(resposta) != nil || nd.Root() == nil || rd.Root() == nil {
		return nil
	}
	var prot *etree.Element
	var busca func(e *etree.Element)
	busca = func(e *etree.Element) {
		if e.Tag == "protNFe" && prot == nil {
			prot = e
			return
		}
		for _, c := range e.ChildElements() {
			busca(c)
		}
	}
	busca(rd.Root())
	if prot == nil {
		return nil
	}
	proc := etree.NewDocument()
	raiz := proc.CreateElement("nfeProc")
	raiz.CreateAttr("xmlns", "http://www.portalfiscal.inf.br/nfe")
	raiz.CreateAttr("versao", "4.00")
	raiz.AddChild(nd.Root().Copy())
	raiz.AddChild(prot.Copy())
	b, err := proc.WriteToBytes()
	if err != nil {
		return nil
	}
	return b
}

// concluirEmissao grava o resultado da SEFAZ. Usa o contexto de fundo: o resultado é gravado mesmo se o cliente HTTP desistiu.
func (s *Service) concluirEmissao(bg context.Context, id uuid.UUID, p preparoEmissao, r fiscal.Retorno, viaConsulta bool) (NotaFiscal, error) {
	bg = context.WithoutCancel(bg)
	if r.Autorizada() || r.Denegada() {
		// Nunca grava um protocolo de uma chave junto do documento de outra.
		if outra := chaveDoProtocoloDivergente(p.chave, r); outra != "" {
			return NotaFiscal{}, s.chaveDivergente(bg, id, p.reservadoEm, p.chave, outra, r)
		}
	}
	// O XML que será gravado também é conferido: um nfeProc remontado a partir do documento guardado, com o protocolo da resposta,
	// pode misturar chaves mesmo quando o retorno em si não traz o nfeProc.
	var procFinal []byte
	if r.Autorizada() {
		procFinal = r.XMLAutorizado
		if len(procFinal) == 0 && viaConsulta {
			procFinal = remontarProc(p.emissor, p.fn, r.XMLResposta, p.xmlAssinado)
		}
		if outra := chaveDoProtocoloDivergente(p.chave, fiscal.Retorno{XMLAutorizado: procFinal}); outra != "" {
			return NotaFiscal{}, s.chaveDivergente(bg, id, p.reservadoEm, p.chave, outra, r)
		}
	}
	var out NotaFiscal
	err := s.db.Tx(bg, func(tx pgx.Tx) error {
		status := "rejeitada"
		switch {
		case r.Autorizada():
			status = "autorizada"
		case r.Denegada():
			status = "denegada"
		}
		var xml *string
		var recebida any
		if status == "autorizada" {
			b := procFinal
			if len(b) > 0 {
				x := string(b)
				xml = &x
				recebida = dataRecebimento(b)
			} else {
				recebida = time.Now()
			}
		}
		motivo := limpa(r.MotivoAutorizada(), 500)
		if status == "rejeitada" {
			motivo = limpa(r.Mensagem(), 500)
			// Só uma nota que ainda está em rascunho ou rejeitada recebe o resultado (uma inutilização concorrente não é sobrescrita).
			tag, err := tx.Exec(bg, `UPDATE notas_fiscais SET status = 'rejeitada', motivo = $2, cstat = $3, chave = CASE WHEN forma_emissao=9 THEN chave ELSE NULL END, cnf = CASE WHEN forma_emissao=9 THEN cnf ELSE NULL END, protocolo = NULL, xml = CASE WHEN forma_emissao=9 THEN xml ELSE NULL END, autorizada_em = NULL, simulado = $4,
					transmitindo_desde = NULL, emissao_incerta = false, recibo = NULL, xml_enviado = CASE WHEN forma_emissao=9 THEN xml_enviado ELSE NULL END, ambiente = $5, `+reverterSVCSQL+`, updated_at = now() WHERE id = $1 AND status IN ('rascunho', 'rejeitada')`, id, motivo, r.CStat, r.Simulado, int(p.fn.Ambiente))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return apperr.Conflict("A nota mudou de situação durante o envio. Consulte a nota para ver o resultado.")
			}
			if err := audit.Log(bg, tx, "nota_fiscal", id, "rejeitada", map[string]any{"cstat": r.CStat, "motivo": motivo}); err != nil {
				return err
			}
			var e error
			out, e = s.lerNota(bg, tx, id, p.modelo)
			return e
		}
		prot := r.Protocolo
		if status == "autorizada" && p.nota.SubstitutaID != nil {
			// A tentativa normal substituída acabou autorizada: há duas notas autorizadas para a mesma operação.
			motivo = motivoAutorizadaAposSubstituicao
			if p.modelo == NFe {
				motivo = motivoNFeAutorizadaAposSubstituicao
			}
		}
		tag, err := tx.Exec(bg, `UPDATE notas_fiscais SET status = $2, motivo = $3, cstat = $4, protocolo = NULLIF($5, ''), xml = $6, autorizada_em = $7, simulado = $8, chave = $9, cnf = $10,
				transmitindo_desde = NULL, emissao_incerta = false, recibo = NULL, xml_enviado = NULL, updated_at = now() WHERE id = $1 AND status IN ('rascunho', 'rejeitada')`,
			id, status, motivo, r.CStat, prot, xml, recebida, r.Simulado, p.chave, p.cnf)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.Conflict("A nota mudou de situação durante o envio. Consulte a nota para ver o resultado.")
		}
		acao := "autorizada"
		if status == "denegada" {
			acao = "denegada"
		}
		if status == "autorizada" && p.nota.SubstitutaID != nil {
			acao = "autorizada_apos_substituicao"
		}
		if err := audit.Log(bg, tx, "nota_fiscal", id, acao, map[string]any{"protocolo": prot, "cstat": r.CStat, "motivo": motivo, "simulado": r.Simulado, "consulta": viaConsulta}); err != nil {
			return err
		}
		if status == "autorizada" && p.modelo == NFe {
			if err := realinharFinanceiro(bg, tx, id, p.nota.Numero); err != nil {
				return err
			}
		}
		var e error
		out, e = s.lerNota(bg, tx, id, p.modelo)
		return e
	})
	if err != nil {
		return NotaFiscal{}, err
	}
	if out.ID == uuid.Nil {
		return s.obterAposEmissao(bg, id, p.modelo)
	}
	return out, nil
}

func (s *Service) obterAposEmissao(ctx context.Context, id uuid.UUID, modelo int) (NotaFiscal, error) {
	ctx = context.WithoutCancel(ctx)
	var n NotaFiscal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		n, err = s.lerNota(ctx, tx, id, modelo)
		return err
	})
	return n, err
}

// EmitirLote emite as notas na ordem do número, uma de cada vez. Falha de uma não interrompe as outras.
func (s *Service) EmitirLote(ctx context.Context, modelo int, ids []uuid.UUID) ([]ResultadoEmissao, error) {
	if err := modeloValido(modelo); err != nil {
		return nil, err
	}
	if err := perms.Require(ctx, "fiscal.notas.emitir"); err != nil {
		return nil, err
	}
	numeros := map[uuid.UUID]int64{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx) // nota de outra loja responde como inexistente, sem número
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, numero FROM notas_fiscais WHERE id = ANY($1) AND modelo = $2 AND deleted_at IS NULL
			AND (NOT $3::boolean OR loja_id = ANY($4))`, ids, modelo, restrito, lojas)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var n int64
			if err := rows.Scan(&id, &n); err != nil {
				return err
			}
			numeros[id] = n
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	ordem := make([]uuid.UUID, 0, len(ids))
	visto := map[uuid.UUID]bool{}
	for _, id := range ids {
		if !visto[id] {
			visto[id] = true
			ordem = append(ordem, id)
		}
	}
	// Ordem crescente de número (insertion sort: lotes são pequenos e a ordem de entrada decide os empates).
	for i := 1; i < len(ordem); i++ {
		for j := i; j > 0 && numeros[ordem[j]] < numeros[ordem[j-1]]; j-- {
			ordem[j], ordem[j-1] = ordem[j-1], ordem[j]
		}
	}
	out := make([]ResultadoEmissao, 0, len(ordem))
	for _, id := range ordem {
		r := ResultadoEmissao{ID: id, Modelo: modelo, Numero: numeros[id]}
		if _, ok := numeros[id]; !ok {
			r.Erro = "Nota fiscal não encontrada."
			out = append(out, r)
			continue
		}
		n, err := s.Emitir(ctx, modelo, id)
		if err != nil {
			if e, ok := apperr.As(err); ok {
				r.Erro = e.Msg
				if len(e.Fields) > 0 {
					r.Erro = e.Error()
				}
			} else {
				r.Erro = "Falha inesperada ao emitir a nota."
			}
			if a, e2 := s.obterAposEmissao(ctx, id, modelo); e2 == nil {
				r.Status, r.Motivo = a.Status, a.Motivo
			}
		} else {
			r.Status, r.Motivo = n.Status, n.Motivo
		}
		out = append(out, r)
	}
	return out, nil
}

// ---------- Consulta ----------

type ConsultaNota struct {
	Nota       NotaFiscal `json:"nota"`
	CStat      int        `json:"cstat"`
	Motivo     string     `json:"motivo"`
	Protocolo  string     `json:"protocolo"`
	Atualizada bool       `json:"atualizada" doc:"A situação da nota mudou por causa desta consulta"`
}

const (
	motivoAusenciaComInutilizacao = "Ausência confirmada na consulta: inutilize a numeração da tentativa normal"
	motivoAusenciaSemInutilizacao = "Ausência da tentativa normal confirmada na consulta à SEFAZ."
)

// motivoNotaSQL adapta nas leituras a orientação gravada antes da dispensa na Bahia.
const motivoNotaSQL = `CASE WHEN n.motivo = '` + motivoAusenciaComInutilizacao + `'
	AND EXISTS (SELECT 1 FROM fiscal_lojas f WHERE f.loja_id = n.loja_id AND f.uf = 'BA')
	THEN '` + motivoAusenciaSemInutilizacao + `' ELSE coalesce(n.motivo,'') END`

// Consultar pergunta à SEFAZ pela chave. Se a SEFAZ confirma uma autorização, denegação ou cancelamento que a nota ainda
// não registrava (resposta perdida), a nota é atualizada.
func (s *Service) Consultar(ctx context.Context, modelo int, id uuid.UUID) (ConsultaNota, error) {
	return s.consultar(ctx, modelo, id, false)
}

// consultar com soAutorizacao só grava o que a SEFAZ tem autorizado ou denegado (a conferência automática do servidor reserva):
// ausência e rejeição ficam para a consulta pedida por alguém.
func (s *Service) consultar(ctx context.Context, modelo int, id uuid.UUID, soAutorizacao bool) (ConsultaNota, error) {
	if err := modeloValido(modelo); err != nil {
		return ConsultaNota{}, err
	}
	// A consulta pode autorizar, denegar ou cancelar a nota (resposta perdida): exige a mesma permissão de emitir.
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.notas.emitir"); err != nil {
		return ConsultaNota{}, err
	}
	var p preparoEmissao
	var statusAntes string
	var incertaAntes bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nota, err := s.lerNota(ctx, tx, id, modelo)
		if err != nil {
			return err
		}
		if nota.Chave == "" {
			return apperr.Conflict("Esta nota ainda não foi enviada à SEFAZ: não há chave de acesso para consultar.")
		}
		var recibo, xmlEnviado *string
		if err := tx.QueryRow(ctx, `SELECT recibo, xml_enviado FROM notas_fiscais WHERE id = $1`, id).Scan(&recibo, &xmlEnviado); err != nil {
			return err
		}
		cfg, err := lerConfig(ctx, tx, nota.LojaID, false)
		if err != nil {
			return err
		}
		em, err := s.emissorDaNota(ctx, tx, cfg, modelo, nota.Ambiente, nota.FormaEmissao)
		if err != nil {
			return err
		}
		nf, _ := s.paraNotaFiscal(ctx, nota, cfg, nota.Ambiente, "", time.Now())
		if ehSVC(nota.FormaEmissao) {
			// Só a chave responde na SVC-RS (sem consulta de recibo); o documento é o guardado.
			if nota.FormaEmissao == 7 {
				recibo = nil
			}
			var snapshot []byte
			if err := tx.QueryRow(ctx, `SELECT contingencia_nota FROM notas_fiscais WHERE id=$1`, id).Scan(&snapshot); err != nil {
				return err
			}
			if err := json.Unmarshal(snapshot, &nf); err != nil {
				return err
			}
		}
		if rec, ok := cnfDe(nota.Chave); ok {
			nf.CodigoNumerico = rec
		}
		p = preparoEmissao{modelo: modelo, nota: nota, cfg: cfg, fn: nf, emissor: em, chave: nota.Chave, cnf: nf.CodigoNumerico}
		if recibo != nil {
			p.recibo = *recibo
		}
		if xmlEnviado != nil {
			p.xmlAssinado = []byte(*xmlEnviado)
		}
		statusAntes = nota.Status
		incertaAntes = nota.EmissaoIncerta
		return nil
	})
	if err != nil {
		return ConsultaNota{}, err
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	var r fiscal.Retorno
	confirmada := false
	// Nota parada depois de um 539 sem chave aproveitável (sem divergência registrada): só a consulta da própria chave decide.
	pendente539 := parada539SemChave(p.nota)
	if incertaAntes && p.recibo != "" && !pendente539 {
		// Lote enviado e ainda sem resultado: o recibo guardado é o que responde.
		r, confirmada, err = s.confirmarPendente(cctx, &p)
	} else {
		r, err = p.emissor.Consultar(cctx, p.chave)
	}
	if err != nil {
		return ConsultaNota{}, apperr.Conflict("Não foi possível consultar a SEFAZ: " + limpa(err.Error(), 300) + ".")
	}
	motivo := r.MotivoComOrientacao()
	if r.CStat == 120 {
		motivo = r.MotivoAutorizada()
	}
	out := ConsultaNota{CStat: r.CStat, Motivo: limpa(motivo, 300), Protocolo: r.Protocolo}
	if soAutorizacao && !r.Autorizada() && !r.Denegada() {
		return out, nil
	}
	// NF-e do servidor reserva e tentativa normal substituída: o 217 é a prova de que aquele autorizador não tem a nota, mas só algum
	// tempo depois do envio.
	semResposta := statusAntes == "rascunho" || statusAntes == "rejeitada"
	// Com um conflito de chave registrado (539), o 217 não apaga nada: a saída é «Conciliar».
	ausencia := modelo == NFe && r.CStat == 217 && !pendente539 && p.nota.Divergencia == nil && semResposta && (p.nota.SubstitutaID != nil || incertaAntes && ehSVC(p.nota.FormaEmissao))
	recente := false
	if ausencia && !r.Simulado {
		if recente, err = s.envioRecente(ctx, id, p.chave); err != nil {
			return out, err
		}
	}
	switch {
	case recente:
		out.Motivo = motivoAusenciaRecente
	case ausencia && ehSVC(p.nota.FormaEmissao):
		if err := s.registrarAusenciaSVC(context.WithoutCancel(ctx), id, p); err != nil {
			return out, err
		}
		out.Atualizada = true
	case r.CStat == 217 && pendente539:
		// A SEFAZ recusou esta chave (539) e confirma que não a tem (217): a numeração é de outra chave. Rejeição definitiva, com outro
		// número; a nota volta editável e pode ser excluída.
		var n NotaFiscal
		ant := s.enviosAnterioresAusentes(cctx, p.emissor, id, p.nota.Numero, p.nota.Ambiente, p.chave)
		switch {
		case ant.Divergente != "":
			// A SEFAZ tem um envio anterior desta nota (outra chave): a nota entra na conciliação (Conciliar).
			_ = s.chaveDivergente(ctx, id, time.Time{}, p.chave, ant.Divergente, ant.Retorno)
			out.Motivo = "A SEFAZ tem esta nota com outra chave (envio anterior). Use Conciliar para adotar o documento dela ou desistir desta nota."
			out.Atualizada = true
			if out.Nota, err = s.obterAposEmissao(ctx, id, modelo); err != nil {
				return out, err
			}
			return out, nil
		case ant.Espera:
			err = errEnvioAnteriorOutraChave
		default:
			n, err = s.numeroUsadoNaSefaz(ctx, id, modelo, p.nota.Ambiente, nil, p.chave, "", ant.Ausentes, r)
		}
		if errors.Is(err, errEnvioAnteriorOutraChave) {
			out.Motivo = "A SEFAZ não tem esta chave, mas esta nota já foi enviada com o mesmo número e outra chave, que ainda não foi confirmada. Consulte novamente em instantes."
			if out.Nota, err = s.obterAposEmissao(ctx, id, modelo); err != nil {
				return out, err
			}
			return out, nil
		} else if err != nil {
			return out, err
		}
		out.Motivo = limpa(n.Motivo, 300)
		out.Nota, out.Atualizada = n, true
		return out, nil
	case r.CStat == 217 && p.nota.SubstitutaID != nil && statusAntes != "autorizada" && statusAntes != "cancelada":
		motivo := motivoAusenciaComInutilizacao
		if p.cfg.UF == "BA" {
			motivo = motivoAusenciaSemInutilizacao
		}
		bg := context.WithoutCancel(ctx)
		err = s.db.Tx(bg, func(tx pgx.Tx) error {
			tag, e := tx.Exec(bg, `UPDATE notas_fiscais SET emissao_incerta=false,cstat=217,motivo=$2,updated_at=now() WHERE id=$1 AND contingencia_substituta_id IS NOT NULL AND transmitindo_desde IS NULL AND status IN ('rascunho','rejeitada')`, id, motivo)
			if e != nil {
				return e
			}
			if tag.RowsAffected() == 0 {
				return apperr.Conflict("A tentativa mudou durante a consulta.")
			}
			return audit.Log(context.WithoutCancel(ctx), tx, "nota_fiscal", id, "conciliacao_ausencia_confirmada", map[string]any{"substituta_id": p.nota.SubstitutaID, "cstat": 217})
		})
		if err != nil {
			return out, err
		}
		out.Atualizada = true
	case (r.Autorizada() || r.Denegada() || (incertaAntes && confirmada && p.recibo != "" && !respostaIncerta(r))) && statusAntes != "autorizada" && statusAntes != "denegada" && statusAntes != "cancelada":
		// Autorizada, denegada, ou rejeitada pelo resultado do lote (o recibo mostra a rejeição da própria nota).
		var n NotaFiscal
		if n, err = s.concluirEmissao(ctx, id, p, r, true); err != nil {
			return out, err
		}
		out.Nota, out.Atualizada = n, true
		return out, nil
	case (r.CStat == 101 || r.CStat == 151 || r.CStat == 155) && statusAntes == "autorizada":
		bg := context.WithoutCancel(ctx)
		err = s.db.Tx(bg, func(tx pgx.Tx) error {
			if _, err := tx.Exec(bg, `UPDATE notas_fiscais SET status = 'cancelada', cancelada_em = now(), motivo = $2, cstat = $3, updated_at = now() WHERE id = $1`, id, limpa(r.XMotivo, 300), r.CStat); err != nil {
				return err
			}
			if modelo == NFe {
				outras, err := cadeiaDe(bg, tx, id, false)
				if err != nil {
					return err
				}
				if a, ok := autorizadaDaCadeia(outras); ok {
					if _, err := moverFinanceiro(bg, tx, id, a); err != nil {
						return err
					}
				}
			}
			return audit.Log(bg, tx, "nota_fiscal", id, "cancelamento_confirmado", map[string]any{"cstat": r.CStat, "origem": "consulta"})
		})
		if err != nil {
			return out, err
		}
		out.Atualizada = true
	}
	out.Nota, err = s.obterAposEmissao(ctx, id, modelo)
	return out, err
}

// cnfDe extrai o cNF (posições 36 a 43) de uma chave de 44 dígitos.
func cnfDe(chave string) (string, bool) {
	if len(chave) != 44 {
		return "", false
	}
	return chave[35:43], true
}

// ---------- Eventos: cancelamento e carta de correção ----------

type EventoNota struct {
	ID        uuid.UUID `json:"id"`
	NotaID    uuid.UUID `json:"nota_id"`
	NotaNum   int64     `json:"nota_numero"`
	Tipo      string    `json:"tipo" enum:"cancelamento,cancelamento_substituicao,carta_correcao"`
	Sequencia int       `json:"sequencia"`
	Texto     string    `json:"texto"`
	Status    string    `json:"status" enum:"pendente,registrado,rejeitado" doc:"pendente: a carta foi enviada e a SEFAZ não confirmou a resposta"`
	CStat     *int      `json:"cstat"`
	Motivo    string    `json:"motivo"`
	Protocolo string    `json:"protocolo"`
	Simulado  bool      `json:"simulado"`
	AtorNome  string    `json:"ator_nome"`
	CriadoEm  time.Time `json:"criado_em"`
}

func resumoCStat(r fiscal.Retorno) string { return limpa(r.Mensagem(), 300) }

// registrarEvento grava o resultado de um evento. Com eventoID (carta de correção, reservada antes do envio) atualiza a linha pendente;
// sem ele (cancelamento) insere.
func (s *Service) registrarEvento(bg context.Context, tx pgx.Tx, notaID uuid.UUID, eventoID uuid.UUID, tipo string, seq int, texto string, r fiscal.Retorno, ok bool, substitutaID *uuid.UUID) error {
	status := "registrado"
	if !ok {
		status = "rejeitado"
	}
	var xml *string
	if len(r.XMLResposta) > 0 {
		x := string(r.XMLResposta)
		xml = &x
	}
	if eventoID != uuid.Nil {
		_, err := tx.Exec(bg, `UPDATE nota_eventos SET status = $2, cstat = $3, motivo = $4, protocolo = $5, simulado = $6, xml = $7 WHERE id = $1`,
			eventoID, status, r.CStat, limpa(r.MotivoComOrientacao(), 500), r.Protocolo, r.Simulado, xml)
		return err
	}
	_, err := tx.Exec(bg, `INSERT INTO nota_eventos (id, tenant_id, nota_id, tipo, sequencia, texto, status, cstat, motivo, protocolo, simulado, xml, created_by, ator_nome, substituta_id)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
		novoID(), notaID, tipo, seq, texto, status, r.CStat, limpa(r.MotivoComOrientacao(), 500), r.Protocolo, r.Simulado, xml, authctx.Atual(bg).AtorID(), authctx.Atual(bg).Nome, substitutaID)
	return err
}

type preparoEvento struct {
	nota     NotaFiscal
	emissor  fiscal.Emissor
	seq      int
	eventoID uuid.UUID // linha "pendente" da carta de correção; Nil no cancelamento
	evento   fiscal.Evento
}

// reservarEvento trava a nota, confere se o evento é possível e abre o bloqueio de transmissão. A sequência da carta de correção é
// reservada antes do envio (linha "pendente"): se a resposta se perder, a próxima carta usa a sequência seguinte em vez de repetir uma
// que a SEFAZ pode já ter registrado.
func (s *Service) reservarEvento(ctx context.Context, modelo int, id uuid.UUID, tipo, texto string, substitutaID uuid.UUID) (preparoEvento, error) {
	var p preparoEvento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var status string
		var desde *time.Time
		if err := tx.QueryRow(ctx, `SELECT status, transmitindo_desde FROM notas_fiscais WHERE id = $1 AND modelo = $2 AND deleted_at IS NULL FOR UPDATE`, id, modelo).Scan(&status, &desde); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Nota fiscal")
			}
			return err
		}
		if desde != nil && time.Since(*desde) < tempoEnvio {
			return apperr.Conflict("Há um envio desta nota à SEFAZ em andamento. Aguarde o resultado.")
		}
		nota, err := s.lerNota(ctx, tx, id, modelo)
		if err != nil {
			return err
		}
		if status != "autorizada" {
			return apperr.Conflict("Só uma nota autorizada pode receber este evento: ela está " + nomeStatus(status) + ".")
		}
		if tipo != "carta_correcao" {
			inicio := nota.Emissao
			if nota.AutorizadaEm != nil {
				inicio = *nota.AutorizadaEm
			}
			if err := acesso.ConferirMedidas(ctx, tx, nota.LojaID, id, acesso.Valor("fiscal.cancelar_janela_h", acesso.Horas(inicio, time.Now()))); err != nil {
				return err
			}
			if err := recusaCancelarSubstituta(ctx, tx, id); err != nil {
				return err
			}
		}
		seq := 1
		var eventoID uuid.UUID
		if tipo == "carta_correcao" {
			if err := tx.QueryRow(ctx, `SELECT coalesce(max(sequencia), 0) + 1 FROM nota_eventos WHERE nota_id = $1 AND tipo = 'carta_correcao' AND status IN ('registrado', 'pendente')`, id).Scan(&seq); err != nil {
				return err
			}
			if seq > 20 {
				return apperr.InvalidMsg("A nota já tem 20 cartas de correção, o máximo permitido.")
			}
		} else if tipo == "cancelamento" && nota.PrazoCancelar != nil && !nota.Cancelavel {
			orientacao := " Depois do prazo, a regularização é uma nota fiscal de sentido contrário que referencia a chave desta nota."
			if nota.PrazoRegularizacao != nil {
				orientacao = " Se a mercadoria não circulou, use «Regularizar estoque» na nota: ela gera a nota de entrada ou saída para regularizar o estoque, com a chave da nota original e o motivo nas informações complementares, e deve ser emitida até " + br.DataBREm(*nota.PrazoRegularizacao) + " (60 dias da emissão, RICMS-BA, art. 92, §§ 1º e 2º)."
			}
			if modelo == NFCe && strings.HasPrefix(nota.Chave, br.CodigoUF("BA")) {
				orientacao = " Se a mesma operação foi coberta por uma NFC-e em contingência, use Cancelar por substituição dentro do prazo de 168 horas." + orientacao
			}
			return apperr.InvalidMsg("O prazo para cancelar esta nota terminou em " + br.DataHoraBREm(*nota.PrazoCancelar) + "." + orientacao)
		}
		cfg, err := lerConfig(ctx, tx, nota.LojaID, false)
		if err != nil {
			return err
		}
		// O cancelamento vai ao autorizador da nota; carta de correção não existe no servidor reserva (NT 2013.007, §04.3 e §04.4).
		forma := 1
		if tipo != "carta_correcao" {
			forma = nota.FormaEmissao
		}
		em, err := s.emissorDaNota(ctx, tx, cfg, modelo, nota.Ambiente, forma)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE notas_fiscais SET transmitindo_desde = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if tipo == "carta_correcao" {
			eventoID = novoID()
			if _, err := tx.Exec(ctx, `INSERT INTO nota_eventos (id, tenant_id, nota_id, tipo, sequencia, texto, status, motivo, created_by, ator_nome)
				VALUES ($1, app_tenant(), $2, 'carta_correcao', $3, $4, 'pendente', 'Enviada à SEFAZ, sem resposta confirmada', $5, $6)`,
				eventoID, id, seq, texto, authctx.Atual(ctx).AtorID(), authctx.Atual(ctx).Nome); err != nil {
				return err
			}
		}
		ev := fiscal.Evento{Chave: nota.Chave, CNPJ: br.Doc(cfg.CNPJ), Protocolo: nota.Protocolo, Sequencia: seq, Data: time.Now().In(fusoUF(cfg.UF))}
		if tipo == tipoCancelamentoSubstituicao {
			ev.ChaveSubstituta, err = s.validarSubstituicao(ctx, tx, nota, substitutaID, false)
			if err != nil {
				return err
			}
		}
		if tipo != "carta_correcao" {
			ev.Justificativa = texto
		} else {
			ev.Correcao = texto
		}
		p = preparoEvento{nota: nota, emissor: em, seq: seq, eventoID: eventoID, evento: ev}
		return nil
	})
	return p, err
}

func (s *Service) liberarEvento(bg context.Context, id uuid.UUID) {
	_ = s.db.TxRegistrando(bg, "fiscal.nota.libera_reserva_evento", func(tx pgx.Tx) error {
		_, err := tx.Exec(bg, `UPDATE notas_fiscais SET transmitindo_desde = NULL WHERE id = $1`, id)
		return err
	})
}

func contaTexto(texto string, min, max int, campo, rotulo string) (string, error) {
	texto = strings.TrimSpace(texto)
	if n := utf8.RuneCountInString(texto); n < min || n > max {
		return "", apperr.Invalid(map[string]string{campo: fmt.Sprintf("%s deve ter de %d a %d caracteres (atual: %d).", rotulo, min, max, n)})
	}
	return texto, nil
}

// eventoNaConsulta procura, na resposta de uma consulta da nota, o evento (tipo e sequência) já registrado e devolve o protocolo dele.
func eventoNaConsulta(xml []byte, tpEvento string, seq int, chaveSubstituta string) (string, bool) {
	d := etree.NewDocument()
	if len(xml) == 0 || d.ReadFromBytes(xml) != nil || d.Root() == nil {
		return "", false
	}
	filho := func(e *etree.Element, caminho ...string) *etree.Element {
		for _, c := range caminho {
			if e = e.SelectElement(c); e == nil {
				return nil
			}
		}
		return e
	}
	var achou string
	var busca func(e *etree.Element)
	busca = func(e *etree.Element) {
		if achou != "" {
			return
		}
		if e.Tag == "procEventoNFe" {
			if chaveSubstituta != "" {
				ref := filho(e, "evento", "infEvento", "detEvento", "chNFeRef")
				if ref == nil || strings.TrimSpace(ref.Text()) != chaveSubstituta {
					return
				}
			}
			tp, sq := filho(e, "evento", "infEvento", "tpEvento"), filho(e, "evento", "infEvento", "nSeqEvento")
			cs, np := filho(e, "retEvento", "infEvento", "cStat"), filho(e, "retEvento", "infEvento", "nProt")
			if tp != nil && sq != nil && cs != nil && np != nil && strings.TrimSpace(tp.Text()) == tpEvento && strings.TrimSpace(sq.Text()) == fmt.Sprint(seq) &&
				(strings.TrimSpace(cs.Text()) == "135" || strings.TrimSpace(cs.Text()) == "136" || (chaveSubstituta != "" && strings.TrimSpace(cs.Text()) == "155")) {
				achou = strings.TrimSpace(np.Text())
			}
			return
		}
		for _, c := range e.ChildElements() {
			busca(c)
		}
	}
	busca(d.Root())
	return achou, achou != ""
}

// Cancelar envia o evento de cancelamento. A justificativa tem de 15 a 255 caracteres e a nota precisa estar dentro do prazo.
func (s *Service) Cancelar(ctx context.Context, modelo int, id uuid.UUID, justificativa string) (NotaFiscal, error) {
	return s.cancelar(ctx, modelo, id, justificativa, "cancelamento", uuid.Nil)
}

func (s *Service) cancelar(ctx context.Context, modelo int, id uuid.UUID, justificativa, tipo string, substitutaID uuid.UUID) (NotaFiscal, error) {
	if err := modeloValido(modelo); err != nil {
		return NotaFiscal{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.cancelar"); err != nil {
		return NotaFiscal{}, err
	}
	just, err := contaTexto(justificativa, 15, texto.MaxJustificativa, "justificativa", "A justificativa")
	if err != nil {
		return NotaFiscal{}, err
	}
	p, err := s.reservarEvento(ctx, modelo, id, tipo, just, substitutaID)
	if err != nil {
		return NotaFiscal{}, err
	}
	bg := context.WithoutCancel(ctx)
	cctx, cancel := context.WithTimeout(bg, 60*time.Second)
	defer cancel()
	var out NotaFiscal
	var r fiscal.Retorno
	var aceito bool
	err = s.db.Tx(bg, func(tx pgx.Tx) error {
		// Trava primeiro a nota, como gerar/editar: evita inversão de travas com os lançamentos.
		var status string
		if err := tx.QueryRow(bg, "SELECT status FROM notas_fiscais WHERE id = $1 FOR UPDATE", id).Scan(&status); err != nil {
			return err
		}
		if status != "autorizada" {
			return apperr.Conflict("A situação da nota mudou antes do cancelamento.")
		}
		if tipo == tipoCancelamentoSubstituicao {
			chave, err := s.validarSubstituicao(bg, tx, p.nota, substitutaID, true)
			if err != nil {
				return err
			}
			if chave != p.evento.ChaveSubstituta {
				return apperr.Conflict("A chave da NFC-e substituta mudou. Selecione a nota novamente.")
			}
		}
		// Estorna antes do envio e mantém as travas até a resposta: baixa manual impede chegar à SEFAZ.
		//savepoint:ok o savepoint atravessa a chamada de cancelamento à SEFAZ e só é desfeito se ela não foi aceita; db.ComSavepoint fecha na volta da função (QUAL-30)
		if _, err := tx.Exec(bg, "SAVEPOINT financeiro_nota"); err != nil {
			return err
		}
		if err := liberarFinanceiro(bg, tx, modelo, p.nota.Numero, id); err != nil {
			return err
		}
		var err error
		r, err = p.emissor.Cancelar(cctx, p.evento)
		if err != nil {
			return apperr.Conflict("Não foi possível confirmar o cancelamento com a SEFAZ: " + limpa(err.Error(), 300) + ". Consulte a nota antes de tentar novamente.")
		}
		if r.CStat == 573 { // duplicidade de evento: o cancelamento já está registrado se a consulta mostra a nota cancelada
			if c, e := p.emissor.Consultar(cctx, p.nota.Chave); e == nil && (c.CStat == 101 || c.CStat == 151 || c.CStat == 155) {
				if tipo == tipoCancelamentoSubstituicao {
					c.Protocolo, _ = eventoNaConsulta(c.XMLResposta, "110112", 1, p.evento.ChaveSubstituta)
				}
				if tipo != tipoCancelamentoSubstituicao || c.Protocolo != "" {
					r = fiscal.Retorno{CStat: 135, XMotivo: "Cancelamento já registrado (confirmado pela consulta)", Protocolo: c.Protocolo, XMLResposta: c.XMLResposta, Simulado: c.Simulado}
				}
			}
		}
		aceito = r.CStat == 135 || r.CStat == 155
		if !aceito {
			//savepoint:ok o savepoint atravessa a chamada de cancelamento à SEFAZ e só é desfeito se ela não foi aceita; db.ComSavepoint fecha na volta da função (QUAL-30)
			if _, err := tx.Exec(bg, "ROLLBACK TO SAVEPOINT financeiro_nota"); err != nil {
				return err
			}
		}
		var referencia *uuid.UUID
		if tipo == tipoCancelamentoSubstituicao {
			referencia = &substitutaID
		}
		if err := s.registrarEvento(bg, tx, id, uuid.Nil, tipo, 1, just, r, aceito, referencia); err != nil {
			return err
		}
		if aceito {
			if _, err := tx.Exec(bg, `UPDATE notas_fiscais SET status = 'cancelada', cancelada_em = now(), transmitindo_desde = NULL, motivo = $2, updated_at = now() WHERE id = $1`, id, limpa(just, 300)); err != nil {
				return err
			}
			dados := map[string]any{"justificativa": just, "protocolo": r.Protocolo, "cstat": r.CStat}
			if tipo == tipoCancelamentoSubstituicao {
				dados["chave_substituta"] = p.evento.ChaveSubstituta
			}
			if err := audit.Log(bg, tx, "nota_fiscal", id, "cancelada", dados); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(bg, `UPDATE notas_fiscais SET transmitindo_desde = NULL WHERE id = $1`, id); err != nil {
				return err
			}
			if err := audit.Log(bg, tx, "nota_fiscal", id, "cancelamento_recusado", map[string]any{"justificativa": just, "cstat": r.CStat, "motivo": r.XMotivo}); err != nil {
				return err
			}
		}
		var e error
		out, e = s.lerNota(bg, tx, id, modelo)
		return e
	})
	if err != nil {
		s.liberarEvento(bg, id)
		return NotaFiscal{}, err
	}
	if !aceito {
		return out, apperr.InvalidMsg("A SEFAZ recusou o cancelamento. " + resumoCStat(r))
	}
	return out, nil
}

// CartaCorrecao envia uma CC-e (só NF-e). O texto tem de ter de 15 a 1000 caracteres; cada nota aceita até 20 cartas.
func (s *Service) CartaCorrecao(ctx context.Context, id uuid.UUID, corpo string) (EventoNota, error) {
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.notas.emitir"); err != nil {
		return EventoNota{}, err
	}
	txt, err := contaTexto(corpo, 15, texto.MaxCorrecao, "texto", "O texto da correção")
	if err != nil {
		return EventoNota{}, err
	}
	p, err := s.reservarEvento(ctx, NFe, id, "carta_correcao", txt, uuid.Nil)
	if err != nil {
		return EventoNota{}, err
	}
	bg := context.WithoutCancel(ctx)
	cctx, cancel := context.WithTimeout(bg, 60*time.Second)
	defer cancel()
	r, err := p.emissor.CartaCorrecao(cctx, p.evento)
	if err != nil {
		// A carta continua "pendente" (a SEFAZ pode tê-la registrado): a próxima usa a sequência seguinte.
		s.liberarEvento(bg, id)
		return EventoNota{}, apperr.Conflict("Não foi possível confirmar a carta de correção com a SEFAZ: " + limpa(err.Error(), 300) + ". Ela ficou na lista como sem confirmação; uma nova carta usa a sequência seguinte.")
	}
	if r.CStat == 573 { // duplicidade de evento: vale como registrada se a consulta mostra a carta com esta sequência
		if c, e := p.emissor.Consultar(cctx, p.nota.Chave); e == nil {
			if prot, ok := eventoNaConsulta(c.XMLResposta, "110110", p.seq, ""); ok {
				r = fiscal.Retorno{CStat: 135, XMotivo: "Carta já registrada (confirmada pela consulta)", Protocolo: prot, XMLResposta: c.XMLResposta, Simulado: c.Simulado}
			}
		}
	}
	aceito := r.CStat == 135 || r.CStat == 155
	var out EventoNota
	err = s.db.Tx(bg, func(tx pgx.Tx) error {
		if err := s.registrarEvento(bg, tx, id, p.eventoID, "carta_correcao", p.seq, txt, r, aceito, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(bg, `UPDATE notas_fiscais SET transmitindo_desde = NULL, updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		acao := "carta_correcao"
		if !aceito {
			acao = "carta_correcao_recusada"
		}
		if err := audit.Log(bg, tx, "nota_fiscal", id, acao, map[string]any{"sequencia": p.seq, "cstat": r.CStat, "protocolo": r.Protocolo}); err != nil {
			return err
		}
		evs, err := listarEventos(bg, tx, "e.nota_id = $1 AND e.tipo = 'carta_correcao' AND e.sequencia = $2 AND e.id = $3", id, p.seq, p.eventoID)
		if err != nil {
			return err
		}
		if len(evs) > 0 {
			out = evs[0]
		}
		return nil
	})
	if err != nil {
		return EventoNota{}, err
	}
	if !aceito {
		return out, apperr.InvalidMsg("A SEFAZ recusou a carta de correção. " + resumoCStat(r))
	}
	return out, nil
}

func listarEventos(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]EventoNota, error) {
	// x:ok sql: onde/where é literal com $n passado pelos chamadores do pacote (todos constantes); valor em arg
	rows, err := tx.Query(ctx, `SELECT e.id, e.nota_id, n.numero, e.tipo, e.sequencia, e.texto, e.status, e.cstat, e.motivo, e.protocolo, e.simulado, e.ator_nome, e.created_at
		FROM nota_eventos e JOIN notas_fiscais n ON n.id = e.nota_id WHERE `+where+` ORDER BY e.created_at DESC, e.sequencia DESC LIMIT 501`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EventoNota{}
	for rows.Next() {
		var e EventoNota
		if err := rows.Scan(&e.ID, &e.NotaID, &e.NotaNum, &e.Tipo, &e.Sequencia, &e.Texto, &e.Status, &e.CStat, &e.Motivo, &e.Protocolo, &e.Simulado, &e.AtorNome, &e.CriadoEm); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return db.TetoLista(ctx, "eventos-nfe", out, 500), rows.Err()
}

// Cartas lista as cartas de correção de uma nota (ou, sem id, as da loja).
func (s *Service) Cartas(ctx context.Context, id uuid.UUID, loja uuid.UUID) ([]EventoNota, error) {
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return nil, err
	}
	var out []EventoNota
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if id != uuid.Nil {
			if _, err = s.lerNota(ctx, tx, id, 0); err != nil {
				return err
			}
			out, err = listarEventos(ctx, tx, "e.nota_id = $1 AND e.tipo = 'carta_correcao'", id)
			return err
		}
		if loja, err = perms.LojaAlvo(ctx, tx, loja); err != nil {
			return err
		}
		out, err = listarEventos(ctx, tx, "n.loja_id = $1 AND e.tipo = 'carta_correcao'", loja)
		return err
	})
	return out, err
}

// ---------- Inutilização ----------

type InutilizacaoInput struct {
	LojaID        *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Padrão: loja atual"`
	Serie         int        `json:"serie" minimum:"0" maximum:"999"`
	Inicial       int64      `json:"inicial" minimum:"1" doc:"Primeiro número a inutilizar"`
	Final         int64      `json:"final" minimum:"1" doc:"Último número a inutilizar"`
	Justificativa string     `json:"justificativa" maxLength:"255" doc:"De 15 a 255 caracteres"`
}

type InutilizacaoNumeracao struct {
	Ambiente      int       `json:"ambiente" enum:"1,2"`
	ID            uuid.UUID `json:"id"`
	Modelo        int       `json:"modelo"`
	Serie         int       `json:"serie"`
	Ano           int       `json:"ano"`
	Inicial       int64     `json:"inicial"`
	Final         int64     `json:"final"`
	Justificativa string    `json:"justificativa"`
	Status        string    `json:"status" enum:"homologada,rejeitada"`
	CStat         *int      `json:"cstat"`
	Motivo        string    `json:"motivo"`
	Protocolo     string    `json:"protocolo"`
	Simulado      bool      `json:"simulado"`
	AtorNome      string    `json:"ator_nome"`
	CriadoEm      time.Time `json:"criado_em"`
}

const maxInutilizar = 1000

// Inutilizar informa à SEFAZ uma faixa de números que não será usada. Notas em rascunho ou rejeitadas dentro da faixa passam
// a "inutilizada"; números sem nota ganham um registro único na lista. Número de nota autorizada, cancelada ou denegada não entra.
func (s *Service) Inutilizar(ctx context.Context, modelo int, in InutilizacaoInput) (InutilizacaoNumeracao, error) {
	if err := modeloValido(modelo); err != nil {
		return InutilizacaoNumeracao{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.cancelar"); err != nil {
		return InutilizacaoNumeracao{}, err
	}
	just, err := contaTexto(in.Justificativa, 15, texto.MaxJustificativa, "justificativa", "A justificativa")
	if err != nil {
		return InutilizacaoNumeracao{}, err
	}
	f := apperr.Fields{}
	if in.Serie < 0 || in.Serie > 999 {
		f.Add("serie", "A série vai de 0 a 999.")
	}
	if in.Inicial < 1 {
		f.Add("inicial", "O número inicial deve ser maior que zero.")
	}
	if in.Final < in.Inicial {
		f.Add("final", "O número final não pode ser menor que o inicial.")
	}
	if in.Final-in.Inicial+1 > maxInutilizar {
		f.Add("final", fmt.Sprintf("Inutilize no máximo %d números por vez.", maxInutilizar))
	}
	if in.Final > 999999999 {
		f.Add("final", "Número acima do limite da NF-e.")
	}
	if err := f.Err(); err != nil {
		return InutilizacaoNumeracao{}, err
	}
	loja := authctx.Atual(ctx).LojaID
	if in.LojaID != nil {
		loja = *in.LojaID
	}
	var em fiscal.Emissor
	var cfg FiscalConfig
	var ambiente int
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		ff := apperr.Fields{}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := confere(ctx, tx, ff, "loja_id", "lojas", loja); err != nil {
			return err
		}
		if err := ff.Err(); err != nil {
			return err
		}
		var err error
		if cfg, err = lerConfig(ctx, tx, loja, false); err != nil {
			return err
		}
		if len(cfg.Pendencias) > 0 {
			return apperr.InvalidMsg("Dados fiscais da loja incompletos: " + strings.Join(cfg.Pendencias, ", ") + ".")
		}
		if inutilizacaoEncerrada(cfg.UF, time.Now().In(br.Fuso)) {
			return apperr.InvalidMsg("A SEFAZ-" + cfg.UF + " não recebe mais pedido de inutilização de numeração (Ajuste SINIEF 38/2026 e 40/2026, desde 11/11/2026). Os números pulados ficam no relatório «Números pulados» da série, que serve de controle da numeração.")
		}
		ambiente = cfg.NFe.Ambiente
		if modelo == NFCe {
			ambiente = cfg.NFCe.Ambiente
		}
		if err := checarFaixa(ctx, tx, loja, modelo, ambiente, in); err != nil {
			return err
		}
		em, err = s.emissorDaLoja(ctx, tx, cfg, modelo, ambiente)
		return err
	})
	if err != nil {
		return InutilizacaoNumeracao{}, err
	}
	hoje := br.HojeData()
	ano := hoje.Year() % 100
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	r, err := em.Inutilizar(cctx, fiscal.Inutilizacao{CNPJ: br.Doc(cfg.CNPJ), Justificativa: just, Ano: ano, Modelo: modelo, Serie: in.Serie, NumeroInicial: int(in.Inicial), NumeroFinal: int(in.Final)})
	if err != nil {
		return InutilizacaoNumeracao{}, apperr.Conflict("Não foi possível confirmar a inutilização com a SEFAZ: " + limpa(err.Error(), 300) + ".")
	}
	ok := r.CStat == 102
	var out InutilizacaoNumeracao
	bg := context.WithoutCancel(ctx)
	err = s.db.Tx(bg, func(tx pgx.Tx) error {
		id := novoID()
		status := "homologada"
		if !ok {
			status = "rejeitada"
		}
		var xml *string
		if len(r.XMLResposta) > 0 {
			x := string(r.XMLResposta)
			xml = &x
		}
		if _, err := tx.Exec(bg, `INSERT INTO fiscal_inutilizacoes (id, tenant_id, loja_id, modelo, serie, ano, numero_inicial, numero_final, justificativa, status, cstat, motivo, protocolo, simulado, xml, created_by, ator_nome, ambiente)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)`,
			id, loja, modelo, in.Serie, ano, in.Inicial, in.Final, just, status, r.CStat, limpa(r.MotivoComOrientacao(), 500), r.Protocolo, r.Simulado, xml, authctx.Atual(bg).AtorID(), authctx.Atual(bg).Nome, ambiente); err != nil {
			return err
		}
		if ok {
			if err := aplicarInutilizacao(bg, tx, loja, modelo, ambiente, in, just, r); err != nil {
				return err
			}
		}
		if err := audit.Log(bg, tx, "fiscal_loja", loja, "numeracao_inutilizada", map[string]any{"modelo": modelo, "serie": in.Serie, "inicial": in.Inicial, "final": in.Final, "status": status, "cstat": r.CStat}); err != nil {
			return err
		}
		lista, err := listarInutilizacoes(bg, tx, "i.id = $1", id)
		if err != nil {
			return err
		}
		if len(lista) > 0 {
			out = lista[0]
		}
		return nil
	})
	if err != nil {
		return InutilizacaoNumeracao{}, err
	}
	if !ok {
		return out, apperr.InvalidMsg("A SEFAZ recusou a inutilização. " + resumoCStat(r))
	}
	return out, nil
}

// checarFaixa barra faixas que tocam notas já usadas (autorizada, cancelada, denegada ou inutilizada) e notas que podem estar
// autorizadas na SEFAZ (envio sem confirmação ou em andamento): inutilizar o número delas seria inutilizar uma nota válida.
func checarFaixa(ctx context.Context, tx pgx.Tx, loja uuid.UUID, modelo, ambiente int, in InutilizacaoInput) error {
	var usada bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM fiscal_inutilizacoes WHERE loja_id=$1 AND modelo=$2 AND ambiente=$3 AND serie=$4 AND status='homologada' AND numero_inicial<=$6 AND numero_final>=$5)`, loja, modelo, ambiente, in.Serie, in.Inicial, in.Final).Scan(&usada); err != nil {
		return err
	}
	if usada {
		return apperr.Invalid(map[string]string{"inicial": "A faixa já foi inutilizada neste ambiente."})
	}
	rows, err := tx.Query(ctx, `SELECT numero, status, (emissao_incerta OR forma_emissao=9), transmitindo_desde FROM notas_fiscais WHERE loja_id = $1 AND modelo = $2 AND serie = $3 AND numero BETWEEN $4 AND $5 AND ambiente=$6 AND deleted_at IS NULL ORDER BY numero`,
		loja, modelo, in.Serie, in.Inicial, in.Final, ambiente)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var n int64
		var st string
		var incerta bool
		var desde *time.Time
		if err := rows.Scan(&n, &st, &incerta, &desde); err != nil {
			return err
		}
		switch st {
		case "rascunho", "rejeitada":
			if incerta || desde != nil {
				return apperr.Invalid(map[string]string{"inicial": fmt.Sprintf("O número %d é de uma nota enviada à SEFAZ que ainda não teve o resultado confirmado: ela pode estar autorizada. Consulte a nota antes de inutilizar.", n)})
			}
		case "autorizada":
			return apperr.Invalid(map[string]string{"inicial": fmt.Sprintf("O número %d é de uma nota autorizada: não pode ser inutilizado. Cancele a nota.", n)})
		default:
			return apperr.Invalid(map[string]string{"inicial": fmt.Sprintf("O número %d já foi usado (nota %s).", n, nomeStatus(st))})
		}
	}
	return rows.Err()
}

func aplicarInutilizacao(ctx context.Context, tx pgx.Tx, loja uuid.UUID, modelo, ambiente int, in InutilizacaoInput, just string, r fiscal.Retorno) error {
	// Serializa com a numeração automática da loja.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM fiscal_lojas WHERE loja_id = $1 FOR UPDATE`, loja); err != nil {
		return err
	}
	motivo := "Numeração inutilizada: " + limpa(just, 200)
	// Trava as notas da faixa e confere de novo: depois da checagem inicial uma delas pode ter sido enviada à SEFAZ.
	// A SEFAZ já inutilizou a faixa, então a inutilização fica registrada; só as notas livres mudam de situação.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM notas_fiscais WHERE loja_id = $1 AND modelo = $2 AND serie = $3 AND numero BETWEEN $4 AND $5 AND ambiente=$6 AND deleted_at IS NULL FOR UPDATE`,
		loja, modelo, in.Serie, in.Inicial, in.Final, ambiente); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE notas_fiscais SET status = 'inutilizada', motivo = $6, cstat = $7, protocolo = NULLIF($8, ''), simulado = $9, chave = NULL, cnf = NULL, emissao_incerta = false, updated_at = now()
		WHERE loja_id = $1 AND modelo = $2 AND serie = $3 AND numero BETWEEN $4 AND $5 AND ambiente=$10 AND deleted_at IS NULL AND status IN ('rascunho', 'rejeitada') AND emissao_incerta = false AND transmitindo_desde IS NULL`,
		loja, modelo, in.Serie, in.Inicial, in.Final, motivo, r.CStat, r.Protocolo, r.Simulado, ambiente); err != nil {
		return err
	}
	usados := map[int64]bool{}
	rows, err := tx.Query(ctx, `SELECT numero FROM notas_fiscais WHERE loja_id = $1 AND modelo = $2 AND serie = $3 AND numero BETWEEN $4 AND $5 AND ambiente=$6 AND deleted_at IS NULL`, loja, modelo, in.Serie, in.Inicial, in.Final, ambiente)
	if err != nil {
		return err
	}
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		usados[n] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	livre := int64(0)
	for n := in.Inicial; n <= in.Final; n++ {
		if !usados[n] {
			livre = n
			break
		}
	}
	if livre > 0 {
		nome := fmt.Sprintf("Numeração inutilizada (%d a %d)", in.Inicial, in.Final)
		if _, err := tx.Exec(ctx, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, serie, numero, origem, status, ambiente, natureza_nome, emissao, motivo, cstat, protocolo, simulado, token, busca, created_by)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, 'manual', 'inutilizada', $6, $7, now(), $8, $9, NULLIF($10, ''), $11, $12, $13, $14)`,
			novoID(), loja, modelo, in.Serie, livre, ambiente, nome, motivo, r.CStat, r.Protocolo, r.Simulado, nil, strings.ToLower(nome), authctx.Atual(ctx).AtorID()); err != nil {
			return err
		}
	}
	return elevarUltimo(ctx, tx, loja, modelo, in.Serie, ambiente, in.Final)
}

func listarInutilizacoes(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]InutilizacaoNumeracao, error) {
	// x:ok sql: onde/where é literal com $n passado pelos chamadores do pacote (todos constantes); valor em arg
	rows, err := tx.Query(ctx, `SELECT i.id, i.ambiente::int, i.modelo::int, i.serie, i.ano::int, i.numero_inicial, i.numero_final, i.justificativa, i.status, i.cstat, i.motivo, i.protocolo, i.simulado, i.ator_nome, i.created_at
		FROM fiscal_inutilizacoes i WHERE `+where+` ORDER BY i.created_at DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InutilizacaoNumeracao{}
	for rows.Next() {
		var x InutilizacaoNumeracao
		if err := rows.Scan(&x.ID, &x.Ambiente, &x.Modelo, &x.Serie, &x.Ano, &x.Inicial, &x.Final, &x.Justificativa, &x.Status, &x.CStat, &x.Motivo, &x.Protocolo, &x.Simulado, &x.AtorNome, &x.CriadoEm); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) Inutilizacoes(ctx context.Context, modelo int, loja uuid.UUID) ([]InutilizacaoNumeracao, error) {
	if err := modeloValido(modelo); err != nil {
		return nil, err
	}
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return nil, err
	}
	var out []InutilizacaoNumeracao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if loja, err = perms.LojaAlvo(ctx, tx, loja); err != nil {
			return err
		}
		out, err = listarInutilizacoes(ctx, tx, "i.loja_id = $1 AND i.modelo = $2", loja, modelo)
		return err
	})
	return out, err
}

// recusaCancelarSubstituta roda dentro da reserva do cancelamento, com a linha da original travada (FOR UPDATE): a conclusão de uma
// consulta simultânea atualiza essa mesma linha e espera esta transação. Assim a conferência vê o estado já concluído, ou a consulta
// conclui depois e o alerta de duplicidade passa a valer; não há garantia sobre a resposta da SEFAZ. A nota que se cancela por substituição (110112) é a original, não a substituta:
//   - original autorizada: a venda ficaria só com a original, sem como conciliar → recusa;
//   - original pendente ou incerta: pode estar autorizada na SEFAZ → consulte antes (exceção: já conciliada como 217, ausente na SEFAZ).
func recusaCancelarSubstituta(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	if err := recusaCancelarOriginalComPendente(ctx, tx, id); err != nil {
		return err
	}
	var numero, modelo int
	var status string
	var incerta bool
	var cstat *int
	var desde *time.Time
	var semChave bool
	err := tx.QueryRow(ctx, `SELECT numero, modelo::int, status, emissao_incerta, cstat, transmitindo_desde, chave IS NULL FROM notas_fiscais WHERE contingencia_substituta_id = $1 AND deleted_at IS NULL LIMIT 1 FOR UPDATE`, id).Scan(&numero, &modelo, &status, &incerta, &cstat, &desde, &semChave)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case status == "autorizada" && modelo == NFe:
		return nil // NF-e: as duas valem e cancela-se a que não acompanhou a mercadoria, qualquer das duas (NT 2013.007, §06.3)
	case status == "autorizada":
		return apperr.Conflict(fmt.Sprintf("Esta NFC-e substitui a nota nº %d, que também foi autorizada. Não a cancele: a nota nº %d (a tentativa normal) é que deve ser cancelada por substituição (evento 110112).", numero, numero))
	case desde != nil && time.Since(*desde) < tempoEnvio:
		return apperr.Conflict(fmt.Sprintf("Há uma consulta da nota nº %d em andamento. Aguarde o resultado antes de cancelar esta.", numero))
	case status == "rejeitada" && !incerta && modelo == NFe && semChave:
		return nil // NF-e recusada em definitivo (sem chave para consultar): a nota do servidor reserva pode ser cancelada
	case status == "rejeitada" && !incerta && (cstat == nil || *cstat != 217):
		return apperr.Conflict(fmt.Sprintf("A tentativa normal (nota nº %d) foi rejeitada pelo resultado do lote: consulte a nota nº %d novamente antes de cancelar esta.", numero, numero))
	case (status == "rascunho" && (incerta || cstat == nil || *cstat != 217)) || (status == "rejeitada" && incerta):
		return apperr.Conflict(fmt.Sprintf("A tentativa normal (nota nº %d) pode ter sido autorizada na SEFAZ: consulte a nota nº %d antes de cancelar esta.", numero, numero))
	}
	return nil
}

// recusaCancelarOriginalComPendente: cancelar a tentativa normal enquanto a nota que a substituiu está sem resposta estornaria as
// contas, e a outra, autorizada depois, ficaria sem elas.
func recusaCancelarOriginalComPendente(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var original bool
	if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT contingencia_substituta_id IS NOT NULL FROM notas_fiscais WHERE id = $1 AND modelo = 55`, id), &original); err != nil || !original {
		return err
	}
	outras, err := cadeiaDe(ctx, tx, id, false)
	if err != nil {
		return err
	}
	for _, e := range outras {
		if e.Incerta && (e.Status == "rascunho" || e.Status == "rejeitada") {
			return apperr.Conflict(fmt.Sprintf("A NF-e nº %d desta mesma operação está sem resposta: consulte a nº %d antes de cancelar esta.", e.Numero, e.Numero))
		}
	}
	return nil
}

// AjustarSondagemParaTeste troca os tempos da sondagem de status e devolve a função que os restaura. Só para testes.
func AjustarSondagemParaTeste(t1, t2 time.Duration) (restaurar func()) {
	a, b := sondagemTempo1, sondagemTempo2
	sondagemTempo1, sondagemTempo2 = t1, t2
	return func() { sondagemTempo1, sondagemTempo2 = a, b }
}
