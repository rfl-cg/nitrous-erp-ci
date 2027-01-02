package notas

// NF-e pelo servidor de contingência (SVC-AN, tpEmis 6; SVC-RS, tpEmis 7), conforme a NT 2013.007 (Portal Nacional da NF-e):
//   - quem ativa e desativa a SVC é a SEFAZ de origem, e a empresa só emite por ela com o status 107 da própria SVC (§04.7);
//   - a consulta ao status da SVC só se faz quando o ambiente normal da SEFAZ não responde (§04.7);
//   - a NF-e já enviada ao ambiente normal sem resposta exige outra numeração na SVC e a tentativa antiga é conciliada quando a
//     SEFAZ voltar: autorizada, há duas notas e a que não acompanhou a mercadoria é cancelada; não recebida, o número é inutilizado
//     (§05.1 e §06.3);
//   - a SVC autoriza, consulta e cancela só as notas dela; carta de correção, outros eventos e inutilização ficam na SEFAZ normal
//     (§04.3 a §04.6).
//
// Nada aqui é automático: a emissão pela SVC pede justificativa e confirmação, e a chave da empresa nasce desligada.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ehSVC diz se a forma de emissão é a de um servidor de contingência (SVC-AN ou SVC-RS).
func ehSVC(forma int) bool { return forma == 6 || forma == 7 }

// nomeSVC devolve o autorizador da forma de emissão ("" na emissão normal e na NFC-e offline).
func nomeSVC(forma int) string {
	switch forma {
	case 6:
		return "SVC-AN"
	case 7:
		return "SVC-RS"
	}
	return ""
}

// reverterSVCSQL é o trecho de UPDATE que devolve à emissão normal a nota que a SEFAZ recusou no servidor reserva: emitir por ele de
// novo pede nova justificativa e confirmação. Nas demais notas não muda nada.
const reverterSVCSQL = `forma_emissao = CASE WHEN forma_emissao IN (6,7) THEN 1 ELSE forma_emissao END,
	contingencia_em = CASE WHEN forma_emissao IN (6,7) THEN NULL ELSE contingencia_em END,
	contingencia_nota = CASE WHEN forma_emissao IN (6,7) THEN NULL ELSE contingencia_nota END`

const (
	msgSVCDesligada = "A emissão pelo servidor reserva (SVC) está desativada. O administrador pode ativá-la em Fiscal › Impostos e certificado › Configurações."
	// motivoSubstituidaSVC fica na tentativa normal enquanto a SEFAZ de origem não confirma o que houve com ela.
	motivoSubstituidaSVC = "Tentativa normal substituída pelo servidor reserva: consultar e conciliar"
	// motivoNFeAutorizadaAposSubstituicao: a tentativa normal também acabou autorizada (NT 2013.007, §06.3).
	motivoNFeAutorizadaAposSubstituicao = "Autorizada depois da substituição: cancele a nota que não acompanhou a mercadoria"
	// prefixoSemResposta abre o motivo gravado quando o envio (ou a consulta) não teve resposta (falhaEnvio).
	prefixoSemResposta = "Sem confirmação da SEFAZ:"
	// limiteStatusSVC é quanto se espera a resposta de status do servidor reserva.
	limiteStatusSVC = 12 * time.Second
)

// ---------- Chave da empresa ----------

// ConfigContingenciaSVC é a chave da empresa para emitir NF-e pelo servidor reserva. Desligada por padrão.
type ConfigContingenciaSVC struct {
	Ativa bool `json:"ativa" doc:"Permite emitir NF-e pelo servidor de contingência (SVC) quando a SEFAZ da UF não responde"`
}

func svcLigada(ctx context.Context, tx pgx.Tx) (bool, error) {
	var ligada bool
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT nfe_svc FROM tenant_config), false)`).Scan(&ligada)
	return ligada, err
}

// ContingenciaSVC devolve a chave da empresa.
func (s *Service) ContingenciaSVC(ctx context.Context) (ConfigContingenciaSVC, error) {
	var out ConfigContingenciaSVC
	if err := perms.Require(ctx, "fiscal.notas.ver|fiscal.auxiliares.ver"); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out.Ativa, err = svcLigada(ctx, tx)
		return err
	})
	return out, err
}

// SalvarContingenciaSVC liga ou desliga a chave: só quem administra a empresa, pelo navegador.
func (s *Service) SalvarContingenciaSVC(ctx context.Context, in ConfigContingenciaSVC) (ConfigContingenciaSVC, error) {
	p, err := perms.ExigirAdministradorNoNavegador(ctx, "Somente o administrador, pelo navegador, pode ativar ou desativar a emissão pelo servidor reserva.")
	if err != nil {
		return ConfigContingenciaSVC{}, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		antes, err := svcLigada(ctx, tx)
		if err != nil || antes == in.Ativa {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tenant_config (tenant_id, nfe_svc) VALUES (app_tenant(), $1) ON CONFLICT (tenant_id) DO UPDATE SET nfe_svc = EXCLUDED.nfe_svc`, in.Ativa); err != nil {
			return err
		}
		acao := "nfe_svc_desligada"
		if in.Ativa {
			acao = "nfe_svc_ligada"
		}
		return audit.Log(ctx, tx, "empresa", p.TenantID, acao, map[string]any{"ativa": in.Ativa})
	})
	return in, err
}

// ---------- Disponibilidade e emissão ----------

// DisponibilidadeSVC diz se uma NF-e pode sair agora pelo servidor reserva.
type DisponibilidadeSVC struct {
	Disponivel  bool   `json:"disponivel"`
	Autorizador string `json:"autorizador" doc:"SVC-AN ou SVC-RS, conforme a UF da loja"`
	Motivo      string `json:"motivo" doc:"Por que está (ou não) disponível"`
	NovoNumero  bool   `json:"novo_numero" doc:"A tentativa normal foi enviada sem resposta: a nota pelo servidor reserva recebe outro número"`
}

// EmissaoSVCInput é o pedido de emissão pelo servidor reserva.
type EmissaoSVCInput struct {
	Justificativa string `json:"justificativa" maxLength:"256" doc:"Motivo da contingência, de 15 a 256 caracteres; é incluído no XML (xJust) e no DANFE"`
	Confirmar     bool   `json:"confirmar" doc:"Confirma que a emissão deve sair pelo servidor reserva"`
}

// preparoSVC é o que as conferências (sem rede) entregam para as consultas e a emissão pelo servidor reserva.
type preparoSVC struct {
	normal preparoEmissao // a nota como está e o emissor da SEFAZ de origem
	svc    fiscal.Emissor
	nf     fiscal.Nota // o documento do servidor reserva (só na emissão)
	// enviada: a tentativa normal saiu e não há resposta definitiva; semResposta: o último envio ou consulta não teve retorno.
	enviada     bool
	semResposta bool
}

// prepararSVC confere, sem falar com a SEFAZ, se a nota pode ir ao servidor reserva. quando != zero monta também o documento com
// essa data de emissão e de entrada em contingência, faz o ensaio do XML e reserva a nota (transmitindo_desde).
func (s *Service) prepararSVC(ctx context.Context, id uuid.UUID, justificativa string, quando time.Time) (preparoSVC, error) {
	var out preparoSVC
	emitir := !quando.IsZero()
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var status, motivo string
		var incerta bool
		var desde *time.Time
		var cnfAntigo, chaveAntiga, reciboAntigo, xmlAntigo *string
		var substituta *uuid.UUID
		var forma int
		if err := travarOrigem(ctx, tx, id); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT status, emissao_incerta, transmitindo_desde, cnf, chave, recibo, xml_enviado, contingencia_substituta_id, forma_emissao::int, coalesce(motivo,'') FROM notas_fiscais WHERE id = $1 AND modelo = 55 AND deleted_at IS NULL FOR UPDATE`, id).Scan(
			&status, &incerta, &desde, &cnfAntigo, &chaveAntiga, &reciboAntigo, &xmlAntigo, &substituta, &forma, &motivo)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Nota fiscal")
		}
		if err != nil {
			return err
		}
		nota, err := s.lerNota(ctx, tx, id, NFe) // confere o acesso à loja antes de revelar qualquer coisa sobre a nota
		if err != nil {
			return err
		}
		ligada, err := svcLigada(ctx, tx)
		if err != nil {
			return err
		}
		switch {
		case !ligada:
			return apperr.Conflict(msgSVCDesligada)
		case substituta != nil:
			return apperr.Conflict("Esta tentativa normal já foi substituída. Consulte-a para conciliar; não a transmita novamente.")
		case status != "rascunho" && status != "rejeitada":
			return apperr.Conflict("Esta nota não pode ser emitida: ela está " + nomeStatus(status) + ".")
		case desde != nil && time.Since(*desde) < tempoEnvio:
			return apperr.Conflict("Esta nota já está sendo enviada à SEFAZ. Aguarde o resultado.")
		case ehSVC(forma):
			return apperr.Conflict("Esta nota já foi enviada pelo " + nomeSVC(forma) + " e aguarda resposta: use «Emitir» para consultar e reenviar.")
		case forma != 1:
			return apperr.Conflict("Só a NF-e de emissão normal vai para o servidor reserva.")
		case nota.Divergencia != nil || nota.CStat != nil && incerta && (*nota.CStat == 204 || *nota.CStat == 539):
			return apperr.Conflict("A SEFAZ já respondeu por esta numeração. Consulte ou concilie a nota antes.")
		}
		if err := conferirCadeia(ctx, tx, id, false); err != nil {
			return err
		}
		cfg, err := lerConfig(ctx, tx, nota.LojaID, false)
		if err != nil {
			return err
		}
		if err := conferirAmbiente(nota, cfg.NFe.Ambiente); err != nil {
			return err
		}
		_, tp, err := fiscal.SVCParaUF(cfg.UF)
		if err != nil {
			return apperr.InvalidMsg("Informe a UF da loja em Fiscal › Impostos e certificado › Configurações: " + err.Error() + ".")
		}
		normal, err := s.emissorDaLoja(ctx, tx, cfg, NFe, nota.Ambiente)
		if err != nil {
			return err
		}
		reserva, err := s.emissorDaNota(ctx, tx, cfg, NFe, nota.Ambiente, tp)
		if err != nil {
			return err
		}
		out = preparoSVC{svc: reserva, enviada: incerta && chaveAntiga != nil, semResposta: incerta && strings.HasPrefix(motivo, prefixoSemResposta)}
		out.normal = preparoEmissao{modelo: NFe, nota: nota, cfg: cfg, emissor: normal}
		if chaveAntiga != nil {
			out.normal.chave = *chaveAntiga
		}
		if reciboAntigo != nil {
			out.normal.recibo = *reciboAntigo
		}
		if xmlAntigo != nil {
			out.normal.xmlAssinado = []byte(*xmlAntigo)
		}
		cnf := ""
		if cnfAntigo != nil && len(*cnfAntigo) == 8 {
			cnf = *cnfAntigo
		}
		nfNormal, _ := s.paraNotaFiscal(ctx, nota, cfg, nota.Ambiente, cnf, quando)
		out.normal.fn, out.normal.cnf = nfNormal, cnf
		if !emitir {
			return nil
		}
		// Daqui em diante valem as mesmas travas da emissão normal, com a data do documento do servidor reserva.
		if err := conferirAlcadaENumero(ctx, tx, NFe, nota); err != nil {
			return err
		}
		if err := nota.ValidarEmissao(); err != nil {
			return err
		}
		doc := nota
		doc.Emissao = quando
		nf, probs := s.paraNotaFiscal(ctx, doc, cfg, nota.Ambiente, "", quando)
		if !out.enviada { // como na emissão normal: a tentativa que já saiu mantém o que levava
			probs.exigirTransporteLigado(doc, cfg)
			probs.exigirVolumeValido(doc)
		}
		if len(probs.lista) > 0 {
			return probs.erro("A nota não pode ser emitida. ")
		}
		// nota-54: a data de saída anterior à emissão (rejeição 506) é recusada antes de reservar qualquer coisa.
		if err := prevalidar(doc, cfg.UF, &quando); err != nil {
			return err
		}
		nf.TipoEmissao = tp
		nf.DataContingencia = quando.In(fusoUF(cfg.UF))
		nf.JustificativaContingencia = justificativa
		if !out.enviada {
			nf.CodigoNumerico = cnf
		}
		if _, cn, err := sefaz.GerarChave(nf); err != nil {
			return apperr.InvalidMsg("Não foi possível montar a chave de acesso: " + err.Error() + ".")
		} else {
			nf.CodigoNumerico = cn
		}
		if _, err := assinarOuGerar(ctx, reserva, nf); err != nil {
			return err
		}
		out.nf = nf
		return tx.QueryRow(ctx, `UPDATE notas_fiscais SET transmitindo_desde = clock_timestamp() WHERE id = $1 RETURNING transmitindo_desde`, id).Scan(&out.normal.reservadoEm)
	})
	return out, err
}

// conferirAlcadaENumero: o que vale para qualquer envio (normal ou servidor reserva): a alçada de valor da nota digitada e o número
// não consumido por outra chave.
func conferirAlcadaENumero(ctx context.Context, tx pgx.Tx, modelo int, nota NotaFiscal) error {
	if nota.Origem == "manual" {
		if err := acesso.ConferirMedidas(ctx, tx, nota.LojaID, nota.ID, acesso.Valor("fiscal.nota_valor", num.DecOuZero(nota.Totais.Total))); err != nil {
			return err
		}
	}
	consumido, err := numeroConsumido(ctx, tx, modelo, nota.LojaID, nota.Serie, nota.Ambiente, nota.Numero)
	if err != nil {
		return err
	}
	if consumido {
		return apperr.Conflict("Esta numeração já foi consumida por outra chave na SEFAZ. Escolha outro número.")
	}
	return nil
}

func conferirAmbiente(nota NotaFiscal, ambienteDaLoja int) error {
	if ambienteDaLoja != nota.Ambiente {
		return apperr.Conflict("A nota foi reservada em outro ambiente. Retorne a loja ao ambiente original para emitir ou crie uma nova nota no ambiente atual.")
	}
	return nil
}

// prevalidar (FIS-01): o que a SEFAZ sempre rejeita é barrado antes de assinar; avisos não barram. Com «envio», confere também a
// data de saída contra a hora dele.
func prevalidar(nota NotaFiscal, uf string, envio *time.Time) error {
	problemas := ConferirNota(nota, uf)
	if envio != nil {
		problemas = append(problemas, regraDataSaida(nota, *envio, uf)...)
	}
	return erroPrevalidacao(problemas)
}

// assinarOuGerar faz o ensaio do documento: assina (motor real) e confere no esquema oficial, ou ao menos monta o XML. O que o envio
// recusaria (assinatura, caractere fora do leiaute etc.) volta como 422. Devolve o XML assinado, se houver.
func assinarOuGerar(ctx context.Context, em fiscal.Emissor, nf fiscal.Nota) ([]byte, error) {
	recusa := func(err error) error {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return err
		}
		return apperr.InvalidMsg("A nota não pode ser emitida: " + err.Error() + ".")
	}
	a, ok := em.(interface {
		AssinarNota(fiscal.Nota) ([]byte, string, error)
	})
	if !ok {
		if _, _, err := sefaz.GerarXML(nf); err != nil {
			return nil, recusa(err)
		}
		return nil, nil
	}
	b, _, err := a.AssinarNota(nf)
	if err != nil {
		return nil, recusa(err)
	}
	if v, ok := em.(interface {
		ValidarAssinado(context.Context, []byte) error
	}); ok {
		if err := v.ValidarAssinado(ctx, b); err != nil {
			return nil, recusa(err)
		}
	}
	return b, nil
}

// estadoDaSEFAZ confirma que o ambiente normal não responde. Sem isso o servidor reserva não é oferecido.
func (s *Service) estadoDaSEFAZ(ctx context.Context, p preparoSVC) (fora bool, motivo string) {
	fora, causa := s.sondarStatus(ctx, p.normal)
	switch {
	case fora:
		return true, "A SEFAZ da UF não responde (" + causa + ")."
	case p.semResposta:
		return true, "O último envio desta nota não teve resposta da SEFAZ."
	}
	return false, "A SEFAZ da UF está respondendo: use o envio normal («Emitir»)."
}

// statusSVC pergunta ao próprio servidor reserva se ele está ativo para a UF: só o 107 libera (NT 2013.007, §04.7).
func statusSVC(ctx context.Context, em fiscal.Emissor, autorizador string) (ativo bool, motivo string) {
	cctx, cancel := context.WithTimeout(ctx, limiteStatusSVC)
	defer cancel()
	r, err := em.StatusServico(cctx)
	switch {
	case err != nil:
		return false, "Não foi possível consultar o " + autorizador + ": " + limpa(err.Error(), 200) + "."
	case r.CStat != 107:
		return false, fmt.Sprintf("O %s não está disponível para a sua UF (cStat %d: %s). A ativação é feita pela SEFAZ.", autorizador, r.CStat, limpa(r.XMotivo, 200))
	}
	return true, "O " + autorizador + " está ativo para a sua UF."
}

// DisponibilidadeSVC consulta a SEFAZ de origem e, só se ela não responder, o servidor reserva. Não altera a nota.
func (s *Service) DisponibilidadeSVC(ctx context.Context, id uuid.UUID) (DisponibilidadeSVC, error) {
	var out DisponibilidadeSVC
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.notas.emitir"); err != nil {
		return out, err
	}
	p, err := s.prepararSVC(ctx, id, "", time.Time{})
	if err != nil {
		return out, err
	}
	_, tp, err := fiscal.SVCParaUF(p.normal.cfg.UF)
	if err != nil {
		return out, apperr.InvalidMsg(err.Error())
	}
	out.Autorizador, out.NovoNumero = nomeSVC(tp), p.enviada
	bg := context.WithoutCancel(ctx)
	fora, motivo := s.estadoDaSEFAZ(bg, p)
	if !fora {
		out.Motivo = motivo
		return out, nil
	}
	ativo, motivoSVC := statusSVC(bg, p.svc, out.Autorizador)
	out.Disponivel, out.Motivo = ativo, motivo+" "+motivoSVC
	return out, nil
}

// EmitirSVC emite a NF-e pelo servidor reserva. Antes de reservar qualquer número consulta a tentativa normal (se houve), confirma
// que a SEFAZ não responde e que o servidor reserva está ativo.
func (s *Service) EmitirSVC(ctx context.Context, id uuid.UUID, in EmissaoSVCInput) (NotaFiscal, error) {
	if err := perms.Require(ctx, "fiscal.notas.emitir"); err != nil {
		return NotaFiscal{}, err
	}
	just, err := contaTexto(in.Justificativa, 15, texto.MaxJustificativaContingencia, "justificativa", "A justificativa")
	if err != nil {
		return NotaFiscal{}, err
	}
	just = limpa(just, texto.MaxJustificativaContingencia)
	if !in.Confirmar {
		return NotaFiscal{}, apperr.Invalid(map[string]string{"confirmar": "Confirme a emissão pelo servidor reserva."})
	}
	s.conferirAntecessoras(context.WithoutCancel(ctx), id, true)
	p, err := s.prepararSVC(ctx, id, just, s.agoraDaEmissao()) // o mesmo relógio da emissão normal: decide o ano das regras
	if err != nil {
		return NotaFiscal{}, err
	}
	bg := context.WithoutCancel(ctx)
	cctx, cancel := context.WithTimeout(bg, 90*time.Second)
	defer cancel()
	reservada := true
	defer func() {
		if reservada {
			s.soltarReservaSVC(bg, id, p.normal.reservadoEm)
		}
	}()
	autorizador := nomeSVC(p.nf.TipoEmissao)
	if p.enviada {
		// A resposta pode só ter se perdido: se a SEFAZ tem a nota, ela vale e nada sai pelo servidor reserva.
		r, achou, errConsulta := s.confirmarPendente(cctx, &p.normal)
		if errConsulta == nil && achou {
			switch {
			case r.Autorizada() || r.Denegada():
				reservada = false
				n, err := s.concluirEmissao(bg, id, p.normal, r, true)
				if err != nil {
					return NotaFiscal{}, err
				}
				return NotaFiscal{}, apperr.Conflict(fmt.Sprintf("A SEFAZ já tinha recebido a nota nº %d (situação: %s): ela não precisa do servidor reserva.", n.Numero, n.Status))
			case r.CStat == 101 || r.CStat == 151 || r.CStat == 155 || r.CStat == 204 || r.CStat == 539:
				return NotaFiscal{}, apperr.Conflict(fmt.Sprintf("A SEFAZ tem registro desta numeração (cStat %d: %s). Consulte a nota antes.", r.CStat, limpa(r.XMotivo, 200)))
			}
		}
	}
	if fora, motivo := s.estadoDaSEFAZ(bg, p); !fora {
		return NotaFiscal{}, apperr.Conflict(motivo)
	}
	if ativo, motivo := statusSVC(bg, p.svc, autorizador); !ativo {
		return NotaFiscal{}, apperr.Conflict(motivo)
	}
	novoID, pronto, err := s.reservarSVC(bg, id, p)
	if err != nil {
		return NotaFiscal{}, err
	}
	reservada = false
	return s.transmitir(ctx, novoID, pronto)
}

func (s *Service) soltarReservaSVC(bg context.Context, id uuid.UUID, reserva time.Time) {
	if err := s.db.TxRegistrando(bg, "fiscal.nota.libera_reserva_svc", func(tx pgx.Tx) error {
		_, err := tx.Exec(bg, `UPDATE notas_fiscais SET transmitindo_desde = NULL WHERE id = $1 AND transmitindo_desde = $2`, id, reserva)
		return err
	}); err != nil {
		slog.WarnContext(bg, "servidor reserva: a reserva da nota não foi liberada", "nota", id, "erro", err)
	}
}

// reservarSVC grava o documento do servidor reserva antes do envio: na tentativa normal que já saiu, em uma nota nova (outro número)
// ligada a ela; na que nunca saiu, na própria nota.
func (s *Service) reservarSVC(ctx context.Context, id uuid.UUID, p preparoSVC) (uuid.UUID, preparoEmissao, error) {
	nf := p.nf
	pronto := p.normal
	pronto.emissor, pronto.fn, pronto.recibo, pronto.xmlAssinado = p.svc, nf, "", nil
	if p.enviada {
		nf.CodigoNumerico = ""
		novoID, np, nnf, err := s.reservarSubstituta(ctx, id, pronto, nf)
		if err != nil {
			return uuid.Nil, pronto, err
		}
		id, pronto, nf = novoID, np, nnf
	} else {
		chave, cnf, err := sefaz.GerarChave(nf)
		if err != nil {
			return uuid.Nil, pronto, apperr.InvalidMsg("Não foi possível montar a chave de acesso: " + err.Error() + ".")
		}
		nf.CodigoNumerico = cnf
		snapshot, err := json.Marshal(nf)
		if err != nil {
			return uuid.Nil, pronto, err
		}
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			// Entre a conferência e a reserva uma tentativa anterior pode ter sido autorizada.
			if err := travarOrigem(ctx, tx, id); err != nil {
				return err
			}
			if err := conferirCadeia(ctx, tx, id, false); err != nil {
				return err
			}
			err := tx.QueryRow(ctx, `UPDATE notas_fiscais SET forma_emissao=$2, emissao=$3, contingencia_em=$4, contingencia_nota=$5, chave=$6, cnf=$7, cstat=NULL, emissao_incerta=true, recibo=NULL,
					transmitindo_desde=clock_timestamp(), updated_at=now() WHERE id=$1 AND transmitindo_desde=$8 AND status IN ('rascunho','rejeitada') AND contingencia_substituta_id IS NULL RETURNING transmitindo_desde`,
				id, nf.TipoEmissao, nf.Emissao, nf.DataContingencia, snapshot, chave, cnf, p.normal.reservadoEm).Scan(&pronto.reservadoEm)
			if err == pgx.ErrNoRows {
				return apperr.Conflict("A nota mudou durante a preparação. Confira a situação dela.")
			}
			if err != nil {
				return db.ConflitoEmCampo(err, "chave", "Já existe uma nota com esta chave de acesso.")
			}
			// Rascunho de 2026 que sai pelo servidor reserva em 2027: o gravado diz o mesmo que o XML.
			if fiscal.PISCOFINSExtinto(nf.Emissao.In(fusoUF(nf.UF))) {
				gravada := p.normal.nota
				return gravarSemPISCOFINS(ctx, tx, &gravada)
			}
			return nil
		})
		if err != nil {
			return uuid.Nil, pronto, err
		}
		pronto.fn, pronto.chave, pronto.cnf = nf, chave, cnf
		pronto.nota.FormaEmissao, pronto.nota.Emissao, pronto.nota.Chave = nf.TipoEmissao, nf.Emissao, chave
	}
	assinado, err := assinarOuGerar(ctx, p.svc, nf)
	if err == nil {
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			var xml *string
			if len(assinado) > 0 {
				x := string(assinado)
				xml = &x
			}
			if _, err := tx.Exec(ctx, `UPDATE notas_fiscais SET xml_enviado=$2 WHERE id=$1 AND transmitindo_desde=$3`, id, xml, pronto.reservadoEm); err != nil {
				return err
			}
			dados := map[string]any{"autorizador": nomeSVC(nf.TipoEmissao), "justificativa": nf.JustificativaContingencia, "numero": pronto.nota.Numero, "chave": pronto.chave}
			if err := audit.Log(ctx, tx, "nota_fiscal", id, "contingencia_svc", dados); err != nil {
				return err
			}
			return audit.Log(ctx, tx, "nota_fiscal", id, "enviada_sefaz", map[string]any{"numero": pronto.nota.Numero, "ambiente": int(nf.Ambiente), "chave": pronto.chave})
		})
	}
	if err != nil {
		// Nada saiu ainda: a reserva é solta e a nota fica aguardando, como qualquer envio interrompido.
		s.soltarReservaSVC(ctx, id, pronto.reservadoEm)
		return uuid.Nil, pronto, apperr.Conflict("Não foi possível preparar o envio ao servidor reserva: " + strings.TrimSuffix(limpa(err.Error(), 200), ".") + ". Use «Emitir» na nota para tentar novamente.")
	}
	pronto.xmlAssinado = assinado
	return id, pronto, nil
}

// esperaAusencia é quanto tempo depois do envio um 217 passa a valer: a SEFAZ pode autorizar num sistema e responder a consulta em
// outro (X-08, cerca de 80 s na BA). É o mesmo total que a homologação espera antes de aceitar o 217.
var esperaAusencia = func() (total time.Duration) {
	for _, pausa := range esperasConsultaHomologacao {
		total += pausa
	}
	return total
}()

const motivoAusenciaRecente = "A SEFAZ ainda não tem esta nota, mas o envio é recente e a ausência só vale alguns minutos depois. Consulte novamente em instantes."

// envioRecente diz se a nota foi enviada com esta chave há menos de esperaAusencia.
func (s *Service) envioRecente(ctx context.Context, id uuid.UUID, chave string) (recente bool, err error) {
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_log WHERE entidade = 'nota_fiscal' AND entidade_id = $1 AND acao = 'enviada_sefaz'
			AND dados->>'chave' = $2 AND created_at > now() - $3 * interval '1 second')`, id, chave, int(esperaAusencia.Seconds())).Scan(&recente)
	})
	return recente, err
}

// registrarAusenciaSVC: o servidor reserva confirmou não ter a nota. Ela volta à emissão normal como recusada (cstat 217), sem a
// chave que não vale: pode ser excluída ou emitida de novo, e o número segue a regra de sempre. A chave fica na auditoria.
func (s *Service) registrarAusenciaSVC(ctx context.Context, id uuid.UUID, p preparoEmissao) error {
	autorizador := nomeSVC(p.nota.FormaEmissao)
	motivo := "O servidor reserva (" + autorizador + ") não tem esta nota (consulta 217). Ela pode ser excluída; só poderá ser emitida novamente se nenhuma outra NF-e desta operação estiver autorizada."
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE notas_fiscais SET status = 'rejeitada', cstat = 217, motivo = $2, chave = NULL, cnf = NULL, protocolo = NULL, xml = NULL,
				xml_enviado = NULL, recibo = NULL, emissao_incerta = false, transmitindo_desde = NULL, `+reverterSVCSQL+`, updated_at = now()
			WHERE id = $1 AND chave = $3 AND emissao_incerta AND forma_emissao IN (6,7) AND status IN ('rascunho', 'rejeitada')
				AND (transmitindo_desde IS NULL OR transmitindo_desde < now() - $4 * interval '1 second')`, id, motivo, p.chave, int(tempoEnvio.Seconds()))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.Conflict("A nota mudou durante a consulta. Consulte novamente.")
		}
		return audit.Log(ctx, tx, "nota_fiscal", id, "conciliacao_ausencia_confirmada",
			map[string]any{"cstat": 217, "chave": p.chave, "autorizador": autorizador, "justificativa": p.fn.JustificativaContingencia})
	})
}

// limiteConciliacaoSVC: tentativas conferidas por rodada da conciliação (a fila gira: as conferidas há mais tempo primeiro).
var limiteConciliacaoSVC = 20

// AjustarConciliacaoSVCParaTeste troca o limite da rodada e devolve a função que o restaura. Só para testes.
func AjustarConciliacaoSVCParaTeste(n int) (restaurar func()) {
	a := limiteConciliacaoSVC
	limiteConciliacaoSVC = n
	return func() { limiteConciliacaoSVC = a }
}

// ConciliarSVC pergunta à SEFAZ pelas tentativas normais substituídas que seguem sem conclusão, de todas as empresas. Roda no job da
// consulta agendada, fora do pedido de quem emite. Só conclui a que a SEFAZ tem autorizada ou denegada; a ausência fica para a
// consulta manual, porque um lote ainda na fila da SEFAZ poderia ser autorizado depois.
func (s *Service) ConciliarSVC(ctx context.Context) {
	rows, err := s.db.Sys.Query(ctx, `SELECT o_tenant, o_nota, o_loja FROM app_svc_pendentes($1)`, limiteConciliacaoSVC)
	if err != nil {
		observ.Falha(ctx, "sefaz.listar_pendentes_svc", err)
		slog.ErrorContext(ctx, "servidor reserva: não foi possível listar as tentativas pendentes", "erro", err)
		return
	}
	type pendente struct{ Tenant, Nota, Loja uuid.UUID }
	pendentes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pendente])
	if err != nil {
		slog.ErrorContext(ctx, "servidor reserva: não foi possível ler as tentativas pendentes", "erro", err)
		return
	}
	for _, p := range pendentes {
		if ctx.Err() != nil {
			return
		}
		cctx := authctx.With(ctx, authctx.Principal{TenantID: p.Tenant, LojaID: p.Loja, Nome: "Conciliação do servidor reserva", Tipo: "sistema", Canal: "agendador", Perms: []string{"fiscal.notas.emitir"}})
		// Marca antes de consultar: a que falhar ou não responder vai para o fim da fila.
		err := s.db.Tx(cctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(cctx, `UPDATE notas_fiscais SET svc_conferida_em = clock_timestamp() WHERE id = $1`, p.Nota)
			return err
		})
		if err == nil {
			_, err = s.consultar(cctx, NFe, p.Nota, true)
		}
		if err != nil {
			slog.WarnContext(cctx, "servidor reserva: consulta da tentativa normal falhou", "nota", p.Nota, "erro", err)
		}
	}
}

// NotaSVC é o que a nota emitida pelo servidor reserva mostra além dos dados comuns.
type NotaSVC struct {
	Autorizador   string     `json:"autorizador" doc:"SVC-AN ou SVC-RS"`
	Desde         time.Time  `json:"desde" doc:"Entrada em contingência (dhCont)"`
	Justificativa string     `json:"justificativa" doc:"xJust"`
	OriginalID    *uuid.UUID `json:"original_id,omitempty" required:"false" doc:"Tentativa normal que esta nota substituiu"`
	OriginalNum   int64      `json:"original_numero,omitempty" required:"false"`
}

func lerNotaSVC(ctx context.Context, tx pgx.Tx, n *NotaFiscal) error {
	var snapshot []byte
	if err := tx.QueryRow(ctx, `SELECT contingencia_nota FROM notas_fiscais WHERE id=$1`, n.ID).Scan(&snapshot); err != nil {
		return err
	}
	var doc fiscal.Nota
	if err := json.Unmarshal(snapshot, &doc); err != nil {
		return err
	}
	x := NotaSVC{Autorizador: nomeSVC(n.FormaEmissao), Desde: doc.DataContingencia, Justificativa: doc.JustificativaContingencia}
	err := tx.QueryRow(ctx, `SELECT id, numero FROM notas_fiscais WHERE contingencia_substituta_id=$1 AND deleted_at IS NULL LIMIT 1`, n.ID).Scan(&x.OriginalID, &x.OriginalNum)
	if err != nil && err != pgx.ErrNoRows {
		return err
	}
	n.ServidorReserva = &x
	return nil
}
