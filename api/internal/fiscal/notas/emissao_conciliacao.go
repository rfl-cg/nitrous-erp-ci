package notas

import (
	"context"
	"crypto/x509"
	"fmt"
	"strings"
	"time"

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
)

// ---------- Conciliação de chave divergente ----------
//
// Quando a SEFAZ já tem a numeração da nota com OUTRA chave (539), a nota espera a conciliação (chaveDivergente). Há duas saídas:
//   - desistir: abandonar esta nota (volta a "rejeitada", editável, com o próximo número livre) e orientar o que fazer com a outra chave;
//   - adotar (X-09d, adocao.go): a outra chave é de fato desta nota; o XML vem da SEFAZ, é conferido nó a nó e o nfeProc é remontado.
// O Nitrous nunca junta o XML de uma chave ao protocolo de outra.

// DivergenciaChave descreve a chave que a SEFAZ autorizou (ou denegou) no lugar da guardada na nota.
type DivergenciaChave struct {
	ChaveSefaz string `json:"chave_sefaz" doc:"Chave de acesso que a SEFAZ tem para esta numeração"`
	Denegada   bool   `json:"denegada" doc:"A SEFAZ denegou essa chave (em vez de autorizar)"`
}

// divergenciaDe lê a divergência pendente da nota: o último chave_divergente depois do último envio. Quem resolve (Conciliar) tira
// a nota do estado incerto, e uma nova tentativa de envio zera a marca.
func divergenciaDe(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*DivergenciaChave, error) {
	var d DivergenciaChave
	err := tx.QueryRow(ctx, `SELECT coalesce(dados->>'chave_sefaz', ''), coalesce((dados->>'denegada')::boolean, false) FROM audit_log
		WHERE entidade = 'nota_fiscal' AND entidade_id = $1 AND acao = 'chave_divergente'
		  AND created_at > coalesce((SELECT max(created_at) FROM audit_log WHERE entidade = 'nota_fiscal' AND entidade_id = $1 AND acao = 'enviada_sefaz'), '-infinity'::timestamptz)
		ORDER BY created_at DESC LIMIT 1`, id).Scan(&d.ChaveSefaz, &d.Denegada)
	if err == pgx.ErrNoRows || (err == nil && d.ChaveSefaz == "") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

type ConciliacaoInput struct {
	Acao string `json:"acao" enum:"adotar,desistir" doc:"adotar: a nota passa a ser a autorizada pela SEFAZ com a outra chave (baixa o XML da SEFAZ e só aceita se for idêntico a esta nota; apenas por sessão de usuário, não por chave de API/MCP); desistir: abandona esta nota (volta a rejeitada, com o próximo número livre) e orienta sobre o tratamento da outra chave"`
}

type ResultadoConciliacao struct {
	Nota       NotaFiscal `json:"nota"`
	ChaveSefaz string     `json:"chave_sefaz" doc:"Chave que a SEFAZ tem para a numeração"`
	Orientacao string     `json:"orientacao" doc:"O que fazer em seguida"`
}

// alvoConciliacao reúne o que a conciliação precisa conferir da nota, lido com a linha travada.
type alvoConciliacao struct {
	nota NotaFiscal
	div  DivergenciaChave
	cfg  FiscalConfig
}

// carregarConciliacao trava a nota e confere que ela está de fato esperando conciliação de chave. reserva é a marca de transmissão que a
// própria adoção abriu (ver adotarNota): ela não conta como envio em andamento para quem a abriu.
func (s *Service) carregarConciliacao(ctx context.Context, tx pgx.Tx, modelo int, id uuid.UUID, reserva *time.Time) (alvoConciliacao, error) {
	var a alvoConciliacao
	var status string
	var incerta bool
	var forma int
	var substituta *uuid.UUID
	var desde *time.Time
	err := tx.QueryRow(ctx, `SELECT status, emissao_incerta, forma_emissao::int, contingencia_substituta_id, transmitindo_desde FROM notas_fiscais WHERE id = $1 AND modelo = $2 AND deleted_at IS NULL FOR UPDATE`, id, modelo).Scan(&status, &incerta, &forma, &substituta, &desde)
	if err == pgx.ErrNoRows {
		return a, apperr.NotFound("Nota fiscal")
	}
	if err != nil {
		return a, err
	}
	if desde != nil && time.Since(*desde) < tempoEnvio && (reserva == nil || !desde.Equal(*reserva)) {
		return a, apperr.Conflict("Há um envio desta nota à SEFAZ em andamento. Aguarde o resultado.")
	}
	if (status != "rascunho" && status != "rejeitada") || !incerta || forma == 9 || substituta != nil {
		return a, apperr.Conflict("Esta nota não está aguardando conciliação de chave.")
	}
	d, err := divergenciaDe(ctx, tx, id)
	if err != nil {
		return a, err
	}
	if d == nil {
		return a, apperr.Conflict("Esta nota não está aguardando conciliação de chave: não há divergência registrada depois do último envio.")
	}
	a.div = *d
	if a.nota, err = s.lerNota(ctx, tx, id, modelo); err != nil {
		return a, err
	}
	a.cfg, err = lerConfig(ctx, tx, a.nota.LojaID, false)
	return a, err
}

// Conciliar resolve uma nota que ficou aguardando por chave divergente (a SEFAZ tem a numeração com outra chave).
func (s *Service) Conciliar(ctx context.Context, modelo int, id uuid.UUID, in ConciliacaoInput) (ResultadoConciliacao, error) {
	if err := modeloValido(modelo); err != nil {
		return ResultadoConciliacao{}, err
	}
	// Desistir mexe na situação da nota: a mesma permissão de emitir/consultar.
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.notas.emitir"); err != nil {
		return ResultadoConciliacao{}, err
	}
	switch in.Acao {
	case "desistir":
		if r, ok, err := s.desistirSemChave(ctx, modelo, id); ok || err != nil {
			return r, err
		}
		return s.desistirDaNota(ctx, modelo, id)
	case "adotar":
		if err := exigirHumano(ctx); err != nil {
			return ResultadoConciliacao{}, err
		}
		return s.adotarNota(ctx, modelo, id)
	}
	return ResultadoConciliacao{}, apperr.Invalid(map[string]string{"acao": "Escolha adotar ou desistir."})
}

// exigirHumano: adotar troca o documento fiscal da nota, então só a sessão de uma pessoa no navegador serve. Chave de API, acesso OAuth
// de agentes (MCP) e o assistente de IA, mesmo com a permissão de emitir, não adotam.
func exigirHumano(ctx context.Context) error {
	p, ok := authctx.From(ctx)
	if !ok || p.Tipo != "usuario" || p.Canal != "api" {
		return apperr.Forbidden("Adotar a nota da SEFAZ exige a sessão de uma pessoa no navegador: chave de API, agentes e o assistente não podem.")
	}
	return nil
}

// intervaloAdocao é o tempo mínimo entre duas tentativas de adotar a mesma nota: a distribuição por chave da SEFAZ recusa consultas repetidas.
func (s *Service) intervaloAdocao() time.Duration {
	switch i := s.configEmissao().IntervaloAdocao; {
	case i < 0:
		return 0
	case i == 0:
		return time.Minute
	default:
		return i
	}
}

func (s *Service) adotarNota(ctx context.Context, modelo int, id uuid.UUID) (ResultadoConciliacao, error) {
	bg := context.WithoutCancel(ctx)
	simulado := s.configEmissao().Simulado
	var alvo alvoConciliacao
	var em fiscal.Emissor
	var cert *x509.Certificate
	var nfce *sefaz.ConfigNFCe
	var reservadoEm time.Time
	// A reserva usa a mesma marca de transmissão da emissão (transmitindo_desde), gravada com a nota travada: uma chamada simultânea
	// que chega depois encontra a nota reservada e recebe o conflito, sem ir à SEFAZ. Quem a abriu a solta se não concluir a adoção.
	err := s.db.Tx(bg, func(tx pgx.Tx) error {
		var err error
		if alvo, err = s.carregarConciliacao(bg, tx, modelo, id, nil); err != nil {
			return err
		}
		if alvo.div.Denegada {
			return apperr.Conflict("A SEFAZ denegou essa chave: uma nota denegada não pode ser adotada. Desista desta nota.")
		}
		if ehSVC(alvo.nota.FormaEmissao) {
			return apperr.Conflict("A nota emitida pelo servidor reserva não pode ser adotada. Desista desta nota.")
		}
		if espera := s.intervaloAdocao(); espera > 0 {
			var recente bool
			if err := tx.QueryRow(bg, `SELECT EXISTS (SELECT 1 FROM audit_log WHERE entidade = 'nota_fiscal' AND entidade_id = $1 AND acao = 'adocao_tentada' AND created_at > now() - make_interval(secs => $2))`, id, espera.Seconds()).Scan(&recente); err != nil {
				return err
			}
			if recente {
				return apperr.Conflict("Já houve uma tentativa de adotar esta nota há instantes. A SEFAZ limita consultas repetidas da mesma chave: aguarde cerca de um minuto e tente novamente.")
			}
		}
		if em, err = s.emissorDaLoja(bg, tx, alvo.cfg, modelo, alvo.nota.Ambiente); err != nil {
			return err
		}
		if !simulado {
			c, err := s.CertificadoDaLoja(bg, tx, alvo.nota.LojaID)
			if err != nil {
				return err
			}
			if cert = c.Folha(); cert == nil {
				return apperr.Conflict("O certificado da loja não está disponível para conferir a assinatura.")
			}
			if modelo == NFCe {
				q, err := s.configNFCeDaLoja(bg, tx, alvo.cfg, alvo.nota.Ambiente)
				if err != nil {
					return err
				}
				// Ainda se pode adotar uma NFC-e v2 emitida antes da troca de versão.
				if q.QRVersao3 && alvo.cfg.temCSC(alvo.nota.Ambiente) {
					anterior, err := s.configNFCeV2(bg, tx, alvo.cfg, alvo.nota.Ambiente)
					if err != nil {
						if _, ok := apperr.As(err); !ok {
							return err
						}
					} else {
						q.IDToken, q.CSC = anterior.IDToken, anterior.CSC
					}
				}
				if q.URLQRCode, q.URLConsulta, err = sefaz.URLsConsultaNFCe(alvo.cfg.UF, fiscal.Ambiente(alvo.nota.Ambiente)); err != nil {
					return apperr.Conflict("Não foi possível conferir o QR Code desta nota: " + err.Error() + ".")
				}
				nfce = &q
			}
		}
		if err := tx.QueryRow(bg, `UPDATE notas_fiscais SET transmitindo_desde = clock_timestamp() WHERE id = $1 RETURNING transmitindo_desde`, id).Scan(&reservadoEm); err != nil {
			return err
		}
		return audit.Log(bg, tx, "nota_fiscal", id, "adocao_tentada", map[string]any{"chave_sefaz": alvo.div.ChaveSefaz})
	})
	if err != nil {
		return ResultadoConciliacao{}, err
	}
	concluida := false
	defer func() {
		if !concluida {
			s.liberarAdocao(bg, id, reservadoEm)
		}
	}()
	buscador, ok := em.(fiscal.EmissorXMLPorChave)
	if !ok {
		return ResultadoConciliacao{}, apperr.Conflict("Este emissor não baixa o XML pela chave. Desista desta nota.")
	}

	// O que o Nitrous geraria para esta nota: a régua da comparação.
	nf, probs := s.paraNotaFiscal(bg, alvo.nota, alvo.cfg, alvo.nota.Ambiente, "", time.Now())
	if len(probs.lista) > 0 {
		return ResultadoConciliacao{}, apperr.Conflict("Os dados da nota ou da loja mudaram desde o envio e não é possível compará-la com a da SEFAZ: " + probs.texto())
	}
	xmlLocal, _, err := sefaz.GerarXML(nf)
	if err != nil {
		return ResultadoConciliacao{}, apperr.Conflict("Não foi possível gerar o XML local para comparar: " + limpa(err.Error(), 300) + ".")
	}
	dl := etree.NewDocument()
	if dl.ReadFromBytes(xmlLocal) != nil || filho(dl.Root(), "infNFe") == nil {
		return ResultadoConciliacao{}, apperr.Conflict("Não foi possível ler o XML local para comparar.")
	}

	// Rede: a consulta confirma que a chave está autorizada e dá o protocolo; a distribuição entrega o XML.
	cctx, cancel := context.WithTimeout(bg, 90*time.Second)
	defer cancel()
	consulta, err := em.Consultar(cctx, alvo.div.ChaveSefaz)
	if err != nil {
		return ResultadoConciliacao{}, apperr.Conflict("Não foi possível consultar a chave na SEFAZ: " + limpa(err.Error(), 300) + ". Tente novamente.")
	}
	if !consulta.Autorizada() {
		return ResultadoConciliacao{}, apperr.Conflict(fmt.Sprintf("A SEFAZ não confirma essa chave como autorizada (cStat %d: %s). Se ela foi cancelada, desista desta nota.", consulta.CStat, limpa(consulta.XMotivo, 200)))
	}
	dist, err := buscador.BaixarXMLPorChave(cctx, br.Doc(alvo.cfg.CNPJ), alvo.div.ChaveSefaz)
	if err != nil {
		return ResultadoConciliacao{}, apperr.Conflict("Não foi possível baixar o XML da outra chave na SEFAZ: " + limpa(err.Error(), 300) + ".")
	}
	var recebido []byte
	achados := 0
	for _, d := range dist.Documentos {
		if strings.HasPrefix(d.Schema, "procNFe") {
			recebido = d.XML
			achados++
		}
	}
	if achados != 1 {
		return ResultadoConciliacao{}, apperr.Conflict(fmt.Sprintf("A SEFAZ não entregou o XML autorizado desta chave (cStat %d: %s). Tente novamente mais tarde; se persistir, desista desta nota.", dist.CStat, limpa(dist.Motivo, 200)))
	}

	v, rec := conferirAdocao(recebido, conferenciaAdocao{nota: alvo.nota, cnpj: br.Doc(alvo.cfg.CNPJ), uf: alvo.cfg.UF, chave: alvo.div.ChaveSefaz, local: filho(dl.Root(), "infNFe"),
		cert: cert, nfce: nfce, consulta: consulta, simulado: simulado})
	if rec != nil {
		_ = s.db.TxRegistrando(bg, "fiscal.nota.adocao_recusada", func(tx pgx.Tx) error {
			return audit.Log(bg, tx, "nota_fiscal", id, "adocao_recusada", map[string]any{"chave_sefaz": alvo.div.ChaveSefaz, "motivo": rec.motivo, "diferencas": rec.diferencas})
		})
		return ResultadoConciliacao{}, rec.paraErro()
	}

	var out NotaFiscal
	err = s.db.Tx(bg, func(tx pgx.Tx) error {
		a, err := s.carregarConciliacao(bg, tx, modelo, id, &reservadoEm)
		if err != nil {
			return err
		}
		if a.div.ChaveSefaz != alvo.div.ChaveSefaz || a.nota.Chave != alvo.nota.Chave || a.nota.Numero != alvo.nota.Numero {
			return apperr.Conflict("A nota mudou durante a conciliação. Confira a situação dela.")
		}
		// O número e a série são os mesmos (é a mesma numeração, só a chave mudou): o contador da loja já os cobre. A emissão e a saída
		// passam a ser as do XML; protocolo e data de recebimento, as da consulta.
		tag, err := tx.Exec(bg, `UPDATE notas_fiscais SET status = 'autorizada', motivo = $2, cstat = $3, protocolo = $4, xml = $5, autorizada_em = $6, simulado = $7, chave = $8, cnf = $9,
				emissao = $10, data_saida = $11, transmitindo_desde = NULL, emissao_incerta = false, recibo = NULL, xml_enviado = NULL, updated_at = now()
				WHERE id = $1 AND status IN ('rascunho', 'rejeitada') AND emissao_incerta AND chave = $12`,
			id, limpa(v.motivo, 500), v.cstat, v.protocolo, string(v.proc), v.recebidoEm, consulta.Simulado, v.chave, v.cnf, v.emissao, v.dataSaida, a.nota.Chave)
		if err != nil {
			return db.ConflitoEmCampo(err, "chave", "Já existe uma nota com esta chave de acesso.")
		}
		if tag.RowsAffected() == 0 {
			return apperr.Conflict("A nota mudou de situação durante a conciliação.")
		}
		if err := audit.Log(bg, tx, "nota_fiscal", id, "conciliada_adotada", map[string]any{"chave_anterior": a.nota.Chave, "chave_adotada": v.chave, "protocolo": v.protocolo, "cstat": v.cstat,
			"numero": a.nota.Numero, "serie": a.nota.Serie, "emissao_anterior": a.nota.Emissao, "emissao_nova": v.emissao, "simulado": consulta.Simulado}); err != nil {
			return err
		}
		out, err = s.lerNota(bg, tx, id, modelo)
		return err
	})
	if err != nil {
		return ResultadoConciliacao{}, err
	}
	concluida = true
	orient := fmt.Sprintf("A nota agora é a que a SEFAZ autorizou (chave %s, protocolo %s). A numeração %d permanece a mesma: apenas a chave foi alterada, e o DANFE e o XML já correspondem a ela. Se esta nota não devia existir, cancele-a pelo fluxo normal de cancelamento, dentro do prazo.", v.chave, v.protocolo, out.Numero)
	return ResultadoConciliacao{Nota: out, ChaveSefaz: v.chave, Orientacao: orient}, nil
}

// liberarAdocao solta a reserva que a adoção abriu, se a nota ainda a traz (ver adotarNota).
func (s *Service) liberarAdocao(bg context.Context, id uuid.UUID, reservadoEm time.Time) {
	_ = s.db.TxRegistrando(bg, "fiscal.nota.libera_reserva_adocao", func(tx pgx.Tx) error {
		_, err := tx.Exec(bg, `UPDATE notas_fiscais SET transmitindo_desde = NULL WHERE id = $1 AND transmitindo_desde = $2`, id, reservadoEm)
		return err
	})
}

// desistirSemChave: a nota parada depois de um 539 em que a SEFAZ não disse qual chave tem (SEFAZ-BA) não tem divergência registrada.
// Desistir dela consulta a SEFAZ pela própria chave: só o 217 (não consta) permite abandoná-la (numeroUsadoNaSefaz, via Consultar).
// ok=false quando a nota não está nesse caso e a desistência segue o caminho da divergência.
func (s *Service) desistirSemChave(ctx context.Context, modelo int, id uuid.UUID) (ResultadoConciliacao, bool, error) {
	var n NotaFiscal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		n, err = s.lerNota(ctx, tx, id, modelo)
		return err
	})
	if err != nil {
		return ResultadoConciliacao{}, false, err
	}
	if !parada539SemChave(n) {
		return ResultadoConciliacao{}, false, nil
	}
	c, err := s.Consultar(ctx, modelo, id)
	if err != nil {
		return ResultadoConciliacao{}, true, err
	}
	if !c.Atualizada || c.Nota.Status != "rejeitada" || c.Nota.EmissaoIncerta {
		return ResultadoConciliacao{}, true, apperr.Conflict(fmt.Sprintf("A SEFAZ não confirmou que esta chave ficou fora da base (cStat %d: %s). Consulte a nota novamente em instantes antes de desistir.", c.CStat, c.Motivo))
	}
	orient := fmt.Sprintf("%s Esta nota voltou a rejeitada (editável) com o nº %d. A numeração %d pertence a outra chave na SEFAZ; não há o que cancelar aqui.", msgNumeroEmUso, c.Nota.Numero, n.Numero)
	return ResultadoConciliacao{Nota: c.Nota, Orientacao: orient}, true, nil
}

func (s *Service) desistirDaNota(ctx context.Context, modelo int, id uuid.UUID) (ResultadoConciliacao, error) {
	bg := context.WithoutCancel(ctx)
	var out NotaFiscal
	var alvo alvoConciliacao
	err := s.db.Tx(bg, func(tx pgx.Tx) error {
		var err error
		if alvo, err = s.carregarConciliacao(bg, tx, modelo, id, nil); err != nil {
			return err
		}
		situacao := "autorizada"
		if alvo.div.Denegada {
			situacao = "denegada"
		}
		numero, err := numeroPara(bg, tx, modelo, alvo.nota.LojaID, alvo.nota.Serie, alvo.nota.Ambiente, id, nil)
		if err != nil {
			return err
		}
		motivo := limpa(fmt.Sprintf("Desistida: a SEFAZ já tem a numeração %d com a chave %s (%s). A nota recebeu outro número para uma nova emissão.", alvo.nota.Numero, alvo.div.ChaveSefaz, situacao), 500)
		tag, err := tx.Exec(bg, `UPDATE notas_fiscais SET status = 'rejeitada', motivo = $2, cstat = 539, chave = NULL, cnf = NULL, protocolo = NULL, xml = NULL, autorizada_em = NULL, xml_enviado = NULL, recibo = NULL,
				emissao_incerta = false, transmitindo_desde = NULL, numero = $3, `+reverterSVCSQL+`, updated_at = now() WHERE id = $1 AND status IN ('rascunho', 'rejeitada') AND emissao_incerta`, id, motivo, numero)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.Conflict("A nota mudou de situação durante a conciliação.")
		}
		if err := audit.Log(bg, tx, "nota_fiscal", id, "conciliada_desistida", map[string]any{"chave_documento": alvo.nota.Chave, "chave_sefaz": alvo.div.ChaveSefaz, "denegada": alvo.div.Denegada, "cancelar_chave": !alvo.div.Denegada, "loja_id": alvo.nota.LojaID, "modelo": modelo, "serie": alvo.nota.Serie, "numero": alvo.nota.Numero, "numero_novo": numero, "ambiente": alvo.nota.Ambiente}); err != nil {
			return err
		}
		out, err = s.lerNota(bg, tx, id, modelo)
		return err
	})
	if err != nil {
		return ResultadoConciliacao{}, err
	}
	orient := fmt.Sprintf("Esta nota voltou a rejeitada (editável). A numeração %d pertence à chave %s; o novo número é %d.", alvo.nota.Numero, alvo.div.ChaveSefaz, out.Numero)
	if alvo.div.Denegada {
		orient += " Essa chave está denegada: uma nota denegada não pode ser cancelada."
	} else {
		orient += fmt.Sprintf(" Cancele a chave %s no emissor que a autorizou (dentro do prazo da UF). Importar o XML dela em Notas de compras não resolve; se não souber qual emissor foi, procure o contador ou o suporte.", alvo.div.ChaveSefaz)
	}
	return ResultadoConciliacao{Nota: out, ChaveSefaz: alvo.div.ChaveSefaz, Orientacao: orient}, nil
}

func filho(e *etree.Element, caminho ...string) *etree.Element {
	for _, t := range caminho {
		if e == nil {
			return nil
		}
		e = e.SelectElement(t)
	}
	return e
}
