package notasservico

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/nfse"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// Importar XML de NFS-e (padrão nacional): serviço tomado (vai para Notas de compras, tipo NFS-e) ou nota emitida em outro sistema
// (vai para as notas de serviço, origem «importada», aprovada e sem edição). Arquivo avulso, vários arquivos ou um .zip.
// Uma falha de um arquivo não derruba os outros: cada um tem o seu resultado (importada, duplicada ou erro com o motivo).

const (
	// MaxXMLsNFSe é o total de XMLs de uma chamada, depois de abrir os .zip.
	MaxXMLsNFSe = 100
	// MaxArquivosEnvioNFSe é o total de arquivos enviados (cada .zip conta um).
	MaxArquivosEnvioNFSe = 50
	// MaxTamanhoZip é o tamanho de um .zip enviado.
	MaxTamanhoZip = 50 << 20
	// maxDescompactadoZip e maxEntradasZip protegem contra .zip bomba: o total de bytes lidos e o número de entradas inspecionadas.
	maxDescompactadoZip = 100 << 20
	maxEntradasZip      = 1000
	// maxRecusados limita as linhas de erro do resultado.
	maxRecusados = 200
)

const (
	SentidoAuto    = "auto"
	SentidoTomada  = "tomada"
	SentidoEmitida = "emitida"
)

// ImportacaoNFSeArquivo é o resultado de um arquivo.
type ImportacaoNFSeArquivo struct {
	Arquivo        string                `json:"arquivo" doc:"Nome do arquivo (dentro de um .zip, «zip/arquivo.xml»)"`
	Status         string                `json:"status" enum:"importada,duplicada,erro"`
	Sentido        string                `json:"sentido" enum:"tomada,emitida," doc:"tomada: serviço contratado pela loja (entra em Notas de compras); emitida: NFS-e emitida pela loja em outro sistema (entra em Notas de serviços). Vazio quando não foi possível ler o arquivo"`
	Mensagem       string                `json:"mensagem"`
	NotaID         *uuid.UUID            `json:"nota_id" doc:"Nota de compra (tomada) ou de serviço (emitida), criada nesta importação ou já existente"`
	Numero         int64                 `json:"numero" doc:"Número da NFS-e (nNFSe); 0 quando não foi possível ler o arquivo"`
	Chave          string                `json:"chave"`
	Avisos         []string              `json:"avisos" doc:"Pontos de atenção que não impedem a importação (esquema XSD, homologação, nota substituta)"`
	Criados        []string              `json:"criados" doc:"Cadastros criados junto com a nota (cliente: nome); vazio se nada foi criado"`
	VerificacaoXML *sefaz.VerificacaoXML `json:"verificacao_xml,omitempty" doc:"Resultado da verificação da assinatura do XML"`
}

type ImportacaoNFSeResultado struct {
	Arquivos   int                     `json:"arquivos" doc:"XMLs processados, depois de abrir os .zip"`
	Importadas int                     `json:"importadas"`
	Duplicadas int                     `json:"duplicadas"`
	Erros      int                     `json:"erros"`
	Detalhes   []ImportacaoNFSeArquivo `json:"detalhes"`
}

// ImportacaoNFSeOpcoes espelha os interruptores da importação de NF-e.
type ImportacaoNFSeOpcoes struct {
	Clientes bool `json:"clientes" doc:"Cadastrar como cliente o tomador de uma NFS-e emitida que ainda não está cadastrado"`
}

const msgSemPermissaoEmitida = "Sem permissão para importar notas de serviços (fiscal.nfse.criar)."

// ImportarXMLNFSe importa os arquivos (XML ou ZIP). sentido: auto (padrão; decide pelo CNPJ da loja), tomada ou emitida.
func (s *Service) ImportarXMLNFSe(ctx context.Context, arqs []notas.ArquivoXML, sentido string, op ImportacaoNFSeOpcoes) (ImportacaoNFSeResultado, error) {
	sentido = strings.ToLower(strings.TrimSpace(sentido))
	switch sentido {
	case "":
		sentido = SentidoAuto
	case SentidoAuto, SentidoTomada, SentidoEmitida:
	default:
		return ImportacaoNFSeResultado{}, apperr.InvalidMsg("O sentido deve ser auto, tomada ou emitida.")
	}
	// A permissão de cada arquivo depende do sentido que ele tiver; sem nenhuma das duas, nem começa.
	podeTomada := perms.Require(ctx, "fiscal.compras.importar") == nil
	erroEmitida := perms.Require(ctx, "fiscal.nfse.criar")
	podeEmitida := erroEmitida == nil
	if !podeTomada && !podeEmitida {
		return ImportacaoNFSeResultado{}, erroEmitida
	}
	if len(arqs) == 0 {
		return ImportacaoNFSeResultado{}, apperr.InvalidMsg("Envie ao menos um arquivo .xml ou .zip.")
	}
	if len(arqs) > MaxArquivosEnvioNFSe {
		return ImportacaoNFSeResultado{}, apperr.InvalidMsg(fmt.Sprintf("Envie até %d arquivos por vez.", MaxArquivosEnvioNFSe))
	}
	xmls, falhas := ExpandirArquivos(arqs)
	res := ImportacaoNFSeResultado{Detalhes: []ImportacaoNFSeArquivo{}}
	res.Detalhes = append(res.Detalhes, falhas...)
	for _, a := range xmls {
		r := s.importarNFSe(ctx, a, sentido, podeTomada, podeEmitida, op)
		// SAAS-03: a linha recusada pelo plano diz o motivo verdadeiro, não «sem permissão».
		if e, ok := apperr.As(erroEmitida); ok && e.Code == perms.CodigoServicoNaoContratado && r.Mensagem == msgSemPermissaoEmitida {
			r.Mensagem = e.Msg
		}
		res.Detalhes = append(res.Detalhes, r)
	}
	res.Arquivos = len(res.Detalhes)
	for _, d := range res.Detalhes {
		switch d.Status {
		case "importada":
			res.Importadas++
		case "duplicada":
			res.Duplicadas++
		default:
			res.Erros++
		}
	}
	return res, nil
}

func erroArquivo(nome, msg string) ImportacaoNFSeArquivo {
	return ImportacaoNFSeArquivo{Arquivo: nome, Status: "erro", Mensagem: msg, Avisos: []string{}, Criados: []string{}}
}

// ExpandirArquivos separa os .xml e abre os .zip (uma só camada, sem pastas de sistema). Devolve os XMLs e, à parte, o resultado de erro dos
// itens recusados (não é .xml, .zip dentro de .zip, passou do limite, .zip ilegível ou com senha). Os limites valem para a chamada inteira:
// no máximo MaxXMLsNFSe XMLs, maxDescompactadoZip bytes descompactados somando todos os .zip, e maxRecusados linhas de erro.
func ExpandirArquivos(arqs []notas.ArquivoXML) ([]notas.ArquivoXML, []ImportacaoNFSeArquivo) {
	var xmls []notas.ArquivoXML
	var falhas []ImportacaoNFSeArquivo
	cheio := false
	orcamento := int64(maxDescompactadoZip)
	adicionar := func(a notas.ArquivoXML) {
		if len(xmls) >= MaxXMLsNFSe {
			if !cheio {
				cheio = true
				falhas = append(falhas, erroArquivo(a.Nome, fmt.Sprintf("O limite de %d arquivos por importação foi excedido: este e os seguintes não foram lidos. Envie o restante em outra importação.", MaxXMLsNFSe)))
			}
			return
		}
		xmls = append(xmls, a)
	}
	for _, a := range arqs {
		if len(falhas) >= maxRecusados {
			falhas = append(falhas, erroArquivo(a.Nome, "Muitos arquivos recusados: este e os seguintes não foram lidos."))
			break
		}
		nome := path.Base(strings.ReplaceAll(a.Nome, "\\", "/"))
		switch {
		case ehZip(a):
			if len(a.Conteudo) > MaxTamanhoZip {
				falhas = append(falhas, erroArquivo(a.Nome, fmt.Sprintf("O .zip excede %d MiB.", MaxTamanhoZip>>20)))
				continue
			}
			if len(xmls) >= MaxXMLsNFSe || orcamento <= 0 {
				if !cheio {
					cheio = true
					msg := fmt.Sprintf("O limite de %d arquivos por importação foi excedido: este e os seguintes não foram lidos. Envie o restante em outra importação.", MaxXMLsNFSe)
					if orcamento <= 0 {
						msg = fmt.Sprintf("O total descompactado excedeu %d MiB: este .zip e os seguintes não foram lidos.", maxDescompactadoZip>>20)
					}
					falhas = append(falhas, erroArquivo(a.Nome, msg))
				}
				continue
			}
			dentro, f := abrirZip(a, &orcamento, MaxXMLsNFSe-len(xmls), maxRecusados-len(falhas))
			falhas = append(falhas, f...)
			for _, d := range dentro {
				adicionar(d)
			}
		case strings.HasSuffix(strings.ToLower(nome), ".xml"):
			adicionar(notas.ArquivoXML{Nome: a.Nome, Conteudo: a.Conteudo})
		default:
			falhas = append(falhas, erroArquivo(a.Nome, "São aceitos apenas arquivos .xml ou .zip com XMLs."))
		}
	}
	return xmls, falhas
}

func ehZip(a notas.ArquivoXML) bool {
	return strings.HasSuffix(strings.ToLower(a.Nome), ".zip") || bytes.HasPrefix(a.Conteudo, []byte("PK\x03\x04"))
}

// abrirZip lê as entradas .xml sem gravar nada em disco. Os nomes das entradas só servem de rótulo: não viram caminho de arquivo.
// orcamento é o que resta de bytes descompactados na chamada inteira (é descontado aqui); vagas, quantos XMLs ainda cabem (lê um a mais, para o chamador avisar do limite); maxFalhas, quantas
// linhas de erro ainda cabem. Estourou qualquer um, para de ler o .zip.
func abrirZip(a notas.ArquivoXML, orcamento *int64, vagas, maxFalhas int) ([]notas.ArquivoXML, []ImportacaoNFSeArquivo) {
	var out []notas.ArquivoXML
	var falhas []ImportacaoNFSeArquivo
	z, err := zip.NewReader(bytes.NewReader(a.Conteudo), int64(len(a.Conteudo)))
	if err != nil {
		return nil, []ImportacaoNFSeArquivo{erroArquivo(a.Nome, "Não foi possível abrir o .zip: o arquivo está corrompido ou não é um .zip.")}
	}
	if len(z.File) > maxEntradasZip {
		return nil, []ImportacaoNFSeArquivo{erroArquivo(a.Nome, fmt.Sprintf("O .zip contém mais de %d itens.", maxEntradasZip))}
	}
	recusar := func(nome, msg string) bool {
		if len(falhas) >= maxFalhas {
			return false
		}
		falhas = append(falhas, erroArquivo(nome, msg))
		return true
	}
	for _, f := range z.File {
		if len(out) > vagas || len(falhas) >= maxFalhas || *orcamento <= 0 {
			break
		}
		nome := strings.ReplaceAll(f.Name, "\\", "/")
		base := path.Base(nome)
		if f.FileInfo().IsDir() || strings.HasPrefix(nome, "__MACOSX/") || strings.HasPrefix(base, ".") {
			continue
		}
		rotulo := a.Nome + "/" + nome
		if !strings.HasSuffix(strings.ToLower(base), ".xml") {
			recusar(rotulo, "São aceitos apenas arquivos .xml dentro do .zip.")
			continue
		}
		if f.UncompressedSize64 > uint64(notas.MaxTamanhoXML) {
			recusar(rotulo, fmt.Sprintf("O arquivo excede %d MiB.", notas.MaxTamanhoXML>>20))
			continue
		}
		if f.Flags&0x1 != 0 {
			recusar(rotulo, "O arquivo está protegido por senha.")
			continue
		}
		rc, err := f.Open()
		if err != nil {
			recusar(rotulo, "Não foi possível abrir este arquivo do .zip.")
			continue
		}
		// O tamanho declarado no cabeçalho pode mentir: lê no máximo o limite do XML mais um byte e desconta do orçamento da chamada.
		b, err := rede.LerCorpo(rc, int64(notas.MaxTamanhoXML))
		rc.Close()
		lido := int64(len(b))
		if errors.Is(err, rede.ErrCorpoGrande) {
			lido = int64(notas.MaxTamanhoXML) + 1 // o excedente também gasta o orçamento, como antes
		} else if err != nil {
			recusar(rotulo, "Não foi possível ler este arquivo do .zip.")
			continue
		}
		*orcamento -= lido
		if *orcamento < 0 {
			recusar(a.Nome, fmt.Sprintf("O total descompactado excedeu %d MiB: o restante não foi lido.", maxDescompactadoZip>>20))
			break
		}
		if errors.Is(err, rede.ErrCorpoGrande) {
			recusar(rotulo, fmt.Sprintf("O arquivo excede %d MiB.", notas.MaxTamanhoXML>>20))
			continue
		}
		out = append(out, notas.ArquivoXML{Nome: rotulo, Conteudo: b})
	}
	return out, falhas
}

func (s *Service) importarNFSe(ctx context.Context, a notas.ArquivoXML, pedido string, podeTomada, podeEmitida bool, op ImportacaoNFSeOpcoes) ImportacaoNFSeArquivo {
	r := erroArquivo(a.Nome, "")
	if len(a.Conteudo) > notas.MaxTamanhoXML {
		r.Mensagem = fmt.Sprintf("O arquivo excede %d MiB.", notas.MaxTamanhoXML>>20)
		return r
	}
	l, err := nfse.Ler(a.Conteudo)
	if err != nil {
		r.Mensagem = "XML recusado: " + err.Error() + "."
		return r
	}
	r.Chave = l.Chave
	r.Numero, _ = strconv.ParseInt(texto.PrimeiroSemAparar(l.NumeroNFSe, l.NumeroDPS), 10, 64)

	var lojas []lojaCNPJ
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, coalesce(cnpj,'') FROM lojas WHERE ativo AND coalesce(cnpj,'') <> '' ORDER BY created_at`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var lj lojaCNPJ
			if err := rows.Scan(&lj.ID, &lj.CNPJ); err != nil {
				return err
			}
			lj.CNPJ = br.Doc(lj.CNPJ)
			lojas = append(lojas, lj)
		}
		return rows.Err()
	})
	if err != nil {
		r.Mensagem = mensagemErro(err)
		return r
	}
	sentido, loja, msg := decidirSentido(l, lojas, authctx.Atual(ctx).LojaID, pedido)
	if msg != "" {
		r.Mensagem = msg
		return r
	}
	r.Sentido = sentido
	if sentido == SentidoTomada && !podeTomada {
		r.Mensagem = "Sem permissão para importar notas de compras (fiscal.compras.importar)."
		return r
	}
	if sentido == SentidoEmitida && !podeEmitida {
		r.Mensagem = msgSemPermissaoEmitida
		return r
	}

	r.VerificacaoXML = sefaz.VerificarNFSeRecebida(a.Conteudo)
	r.Avisos = avisosNFSe(ctx, l, a.Conteudo, r.VerificacaoXML)

	// Como na NF-e emitida: o cliente que faltar é cadastrado antes de gravar a nota; se falhar, vira aviso e a nota segue.
	if sentido == SentidoEmitida && op.Clientes && l.Tomador != nil && br.Doc(l.Tomador.Documento()) != "" {
		t := l.Tomador
		cidade, uf := t.Municipio, t.UF
		if m, ok := ibge.PorCodigo(t.CodMun); ok { // o tomador nacional só traz o código do município
			cidade, uf = m.Nome, m.UF
		}
		_, criado, err := s.fiscal.GarantirPessoa(ctx, cadastros.Cliente, notas.NotaDestinatario{Documento: t.Documento(), Nome: t.Nome, CEP: t.CEP, Logradouro: t.Logradouro,
			Numero: t.Numero, Complemento: t.Complemento, Bairro: t.Bairro, Cidade: cidade, UF: uf, Telefone: t.Fone, Email: t.Email})
		if err != nil {
			r.Avisos = append(r.Avisos, "Tomador não cadastrado: "+mensagemErro(err))
		} else if criado {
			r.Criados = append(r.Criados, "cliente: "+t.Nome)
		}
	}

	var id uuid.UUID
	var duplicada bool
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		var err error
		if sentido == SentidoTomada {
			id, duplicada, err = gravarTomada(ctx, tx, loja, l, a, r.VerificacaoXML)
		} else {
			id, duplicada, err = s.gravarEmitida(ctx, tx, loja, l, a, r.VerificacaoXML)
		}
		return err
	})
	if err != nil {
		r.Mensagem = mensagemErro(err)
		return r
	}
	r.NotaID = &id
	destino := "Notas de compras"
	if sentido == SentidoEmitida {
		destino = "Notas de serviços"
	}
	if duplicada {
		r.Status, r.Mensagem = "duplicada", "Esta NFS-e já está em "+destino+"."
	} else {
		r.Status, r.Mensagem = "importada", "NFS-e importada em "+destino+"."
	}
	return r
}

func mensagemErro(err error) string {
	if e, ok := apperr.As(err); ok && e.Msg != "" {
		return e.Msg
	}
	return "Não foi possível salvar esta NFS-e."
}

type lojaCNPJ struct {
	ID   uuid.UUID
	CNPJ string
}

// decidirSentido acha a loja da empresa pelo CNPJ do XML, como a importação de NF-e: a loja prestadora (emitida) ou a tomadora (tomada).
// Em «auto», a emissão pesa mais: uma nota em que a empresa é prestadora e tomadora é tratada como emitida. Havendo mais de uma loja com o
// mesmo CNPJ, vale a loja ativa do usuário.
func decidirSentido(l *nfse.Lida, lojas []lojaCNPJ, ativa uuid.UUID, pedido string) (string, uuid.UUID, string) {
	if len(lojas) == 0 {
		return "", uuid.Nil, "Nenhuma loja da empresa tem CNPJ cadastrado: informe o CNPJ da loja antes de importar NFS-e."
	}
	achar := func(doc string) uuid.UUID {
		var achada uuid.UUID
		for _, lj := range lojas {
			if doc != "" && lj.CNPJ == doc {
				if lj.ID == ativa {
					return lj.ID
				}
				if achada == uuid.Nil {
					achada = lj.ID
				}
			}
		}
		return achada
	}
	prest := br.Doc(l.Prestador.Documento())
	var toma string
	if l.Tomador != nil {
		toma = br.Doc(l.Tomador.Documento())
	}
	lojaPrest, lojaToma := achar(prest), achar(toma)
	switch pedido {
	case SentidoEmitida:
		if lojaPrest == uuid.Nil {
			return "", uuid.Nil, recusaPrestador(prest)
		}
		return SentidoEmitida, lojaPrest, ""
	case SentidoTomada:
		if lojaToma == uuid.Nil {
			return "", uuid.Nil, "O tomador desta NFS-e não é uma loja da empresa: ela não é um serviço contratado por esta empresa."
		}
		return SentidoTomada, lojaToma, ""
	}
	switch {
	case lojaPrest != uuid.Nil:
		return SentidoEmitida, lojaPrest, ""
	case lojaToma != uuid.Nil:
		return SentidoTomada, lojaToma, ""
	}
	return "", uuid.Nil, "Nem o prestador nem o tomador desta NFS-e são uma loja da empresa (CPF/CNPJ): a nota é de outra empresa."
}

// recusaPrestador é a recusa da importação como emitida quando o prestador não é uma loja: diz se o documento (já sem pontuação,
// ver br.Doc) é CPF ou CNPJ e o mostra com máscara. Sem documento no XML, diz só isso.
func recusaPrestador(doc string) string {
	rotulo := "documento "
	switch len(doc) {
	case 0:
		return "O XML não contém o documento do prestador."
	case 11:
		rotulo = "CPF "
	case 14:
		rotulo = "CNPJ "
	}
	return "O prestador desta NFS-e (" + rotulo + br.FormatDoc(doc) + ") não é uma loja da empresa: ela não foi emitida por esta empresa."
}

func avisosNFSe(ctx context.Context, l *nfse.Lida, xml []byte, v *sefaz.VerificacaoXML) []string {
	avisos := []string{}
	amb := fiscal.Producao
	if l.Ambiente == 2 {
		amb = fiscal.Homologacao
		avisos = append(avisos, "NFS-e de homologação: não tem valor fiscal.")
	}
	if v != nil && v.Status != "valida" {
		avisos = append(avisos, "Assinatura do XML não confirmada: "+strings.TrimSuffix(v.Motivo, ".")+".")
	}
	esquema := nfse.Esquema("NFSe", nfse.LeiauteDoXML(xml))
	if err := nfse.ValidarXSD(ctx, amb, esquema, xml, ""); err != nil {
		avisos = append(avisos, "O XML não confere com o esquema oficial da NFS-e ("+esquema+"): confira se veio do emissor nacional.")
	}
	if competenciaSemPISCOFINS(l.Competencia) && (num.DecOuZero(l.VPis).IsPositive() || num.DecOuZero(l.VCofins).IsPositive()) {
		avisos = append(avisos, avisoPISCOFINSNoXML)
	}
	if l.Substitui != "" {
		avisos = append(avisos, "Esta NFS-e substitui a nota "+l.Substitui+".")
	}
	return avisos
}

// gravarTomada guarda o XML em notas_compras (tipo nfse), idempotente pela chave por loja, como a NF-e de fornecedor.
func gravarTomada(ctx context.Context, tx pgx.Tx, loja uuid.UUID, l *nfse.Lida, a notas.ArquivoXML, v *sefaz.VerificacaoXML) (uuid.UUID, bool, error) {
	doc := br.Doc(l.Prestador.Documento())
	var fid *uuid.UUID
	var pid uuid.UUID
	switch err := tx.QueryRow(ctx, `SELECT id FROM pessoas WHERE papel = 'fornecedor' AND documento = $1 AND deleted_at IS NULL LIMIT 1`, doc).Scan(&pid); {
	case err == nil:
		fid = &pid
	case !errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, false, err
	}
	numero := texto.PrimeiroSemAparar(l.NumeroNFSe, l.NumeroDPS)
	busca := br.Normalize(strings.Join([]string{l.Prestador.Nome, doc, numero, l.Chave, l.Descricao}, " "))
	novo := uuid.Must(uuid.NewV7())
	tag, err := tx.Exec(ctx, `INSERT INTO notas_compras (id, tenant_id, loja_id, tipo, chave, numero, serie, emissao, fornecedor_id, fornecedor_documento, fornecedor_nome, valor_total, xml, busca, created_by, verificacao_xml)
		VALUES ($1, app_tenant(), $2, 'nfse', $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (tenant_id, loja_id, chave) WHERE deleted_at IS NULL DO NOTHING`,
		novo, loja, l.Chave, numero, l.Serie, br.DataEm(l.EmitidaEm), fid, doc, l.Prestador.Nome, num.DecOuZero(l.VServ), string(a.Conteudo), busca, authctx.Atual(ctx).AtorID(), v)
	if err != nil {
		return uuid.Nil, false, err
	}
	if tag.RowsAffected() == 0 {
		var existente uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM notas_compras WHERE loja_id = $1 AND chave = $2 AND deleted_at IS NULL`, loja, l.Chave).Scan(&existente); err != nil {
			return uuid.Nil, false, err
		}
		return existente, true, nil
	}
	return novo, false, audit.Log(ctx, tx, "nota_compra", novo, "importada", map[string]any{"arquivo": a.Nome, "chave": l.Chave, "tipo": "nfse"})
}

// naturezaDoXML traduz a tributação do ISS do XML para a natureza da nota.
func naturezaDoXML(l *nfse.Lida) string {
	switch {
	case l.TpSusp == 1:
		return "susp_judicial"
	case l.TpSusp == 2:
		return "susp_procedimento"
	case l.TribISSQN == 2 || l.TribISSQN == 4:
		return "imune"
	case l.TribISSQN == 3:
		return "tributacao_fora"
	case l.ReducaoBM:
		return "trbc"
	case l.CodMunPrest != "" && l.CodMunIncid != "" && l.CodMunIncid != l.Prestador.CodMun:
		return "tributacao_fora"
	}
	return "tributacao_municipio"
}

// gravarEmitida cria a nota de serviço aprovada com os dados do XML. A chave repetida é duplicada; o mesmo nDPS (loja, ambiente e série)
// com outra chave é erro, porque a numeração da loja não pode ter dois documentos no mesmo número.
func (s *Service) gravarEmitida(ctx context.Context, tx pgx.Tx, loja uuid.UUID, l *nfse.Lida, a notas.ArquivoXML, v *sefaz.VerificacaoXML) (uuid.UUID, bool, error) {
	var existente, lojaExistente uuid.UUID
	switch err := tx.QueryRow(ctx, `SELECT id, loja_id FROM notas_servico WHERE chave = $1`, l.Chave).Scan(&existente, &lojaExistente); {
	case err == nil:
		if err := perms.RequireLoja(ctx, tx, lojaExistente); err != nil {
			return uuid.Nil, false, err
		}
		return existente, true, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, false, err
	}
	serie, errS := strconv.Atoi(l.Serie)
	ndps, errN := strconv.ParseInt(l.NumeroDPS, 10, 64)
	if errS != nil || errN != nil || serie < 0 || ndps < 1 {
		return uuid.Nil, false, apperr.InvalidMsg("A série ou o número da DPS (nDPS) do XML não são numéricos.")
	}
	var ocupada bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notas_servico WHERE loja_id = $1 AND ambiente = $2 AND serie = $3 AND numero = $4)`, loja, l.Ambiente, serie, ndps).Scan(&ocupada); err != nil {
		return uuid.Nil, false, err
	}
	if ocupada {
		return uuid.Nil, false, apperr.Conflict(fmt.Sprintf("Já existe outra nota desta loja com a série %d e o número de DPS %d no mesmo ambiente.", serie, ndps))
	}

	vServ, desc, ded := num.DecOuZero(l.VServ), num.DecOuZero(l.VDescIncond), num.DecOuZero(l.VDeducao)
	base := num.DecOuZero(l.VBC)
	if l.VBC == "" {
		base = vServ.Sub(desc).Sub(ded)
	}
	iss := num.DecOuZero(l.VISS)
	retidoISS := l.TpRetISSQN == 2 || l.TpRetISSQN == 3
	retidoFed := num.DecOuZero(l.VRetIRRF).Add(num.DecOuZero(l.VRetCSLL)).Add(num.DecOuZero(l.VRetCP))
	if l.TpRetPisCofins == 1 {
		retidoFed = retidoFed.Add(num.DecOuZero(l.VPis)).Add(num.DecOuZero(l.VCofins))
	}
	retido := num.DecOuZero(l.VTotalRet)
	if l.VTotalRet == "" {
		retido = retidoFed
		if retidoISS {
			retido = retido.Add(iss)
		}
	}
	liquido := num.DecOuZero(l.VLiq)
	if l.VLiq == "" {
		liquido = vServ.Sub(desc).Sub(retido)
	}
	imp := ImpostosServico{
		IR: ImpostoServico{Valor: valorSeHouver(l.VRetIRRF)}, CSLL: ImpostoServico{Valor: valorSeHouver(l.VRetCSLL)}, INSS: ImpostoServico{Valor: valorSeHouver(l.VRetCP)},
	}
	if l.TpRetPisCofins == 1 {
		imp.PIS, imp.COFINS = ImpostoServico{Valor: valorSeHouver(l.VPis)}, ImpostoServico{Valor: valorSeHouver(l.VCofins)}
	}
	impJSON, _ := json.Marshal(imp)
	var tomJSON []byte
	var tomadorID *uuid.UUID
	if t := l.Tomador; t != nil {
		ts := TomadorServico{Nome: t.Nome, IM: t.IM, CEP: t.CEP, Logradouro: t.Logradouro, Numero: t.Numero, Complemento: t.Complemento, Bairro: t.Bairro,
			Cidade: t.Municipio, UF: t.UF, CodigoMunicipio: t.CodMun, Telefone: t.Fone, Email: t.Email}
		if d := br.Doc(t.Documento()); d != "" {
			ts.Documento = d
			ts.TipoDocumento = "CPF"
			if len(d) == 14 {
				ts.TipoDocumento = "CNPJ"
			}
			var pid uuid.UUID
			switch err := tx.QueryRow(ctx, `SELECT id FROM pessoas WHERE papel = 'cliente' AND documento = $1 AND deleted_at IS NULL LIMIT 1`, d).Scan(&pid); {
			case err == nil:
				tomadorID, ts.PessoaID = &pid, &pid
			case !errors.Is(err, pgx.ErrNoRows):
				return uuid.Nil, false, err
			}
		}
		tomJSON, _ = json.Marshal(ts)
	}
	n := NotaServico{Numero: ndps, NumeroNFSe: l.NumeroNFSe, Descricao: l.Descricao}
	if l.Tomador != nil {
		n.Tomador = &TomadorServico{Nome: l.Tomador.Nome, Documento: br.Doc(l.Tomador.Documento())}
	}
	id := uuid.Must(uuid.NewV7())
	cod := l.CodTribNac
	_, err := tx.Exec(ctx, `INSERT INTO notas_servico (id, tenant_id, loja_id, serie, numero, origem, status, ambiente, natureza, emissao, competencia, municipio_incidencia, municipio_incidencia_nome,
			local_prestacao, municipio_prestacao, tomador_id, tomador, descricao, codigo_tributacao, codigo_municipal, nbs, informacoes,
			valor_servicos, deducoes, descontos, base_calculo, aliquota_iss, valor_iss, iss_retido, impostos, descontar_impostos, total_retido, total_liquido,
			chave, numero_nfse, autorizada_em, xml, simulada, token, busca, created_by, verificacao_xml)
		VALUES ($1, app_tenant(), $2, $3, $4, 'importada', 'aprovada', $5, $6, $7, $8::date, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19,
			$20, $21, $22, $23, $24, $25, $26, $27, false, $28, $29, $30, $31, $32, $33, false, $34, $35, $36, $37)`,
		id, loja, serie, ndps, l.Ambiente, naturezaDoXML(l), l.EmitidaEm, l.Competencia, l.CodMunIncid, l.NomeMunIncid,
		l.CodMunPrest != "" && l.CodMunPrest != l.CodMunIncid, l.CodMunPrest, tomadorID, nilSeVazio(tomJSON), l.Descricao, cod, l.CodTribMun, l.NBS, l.InfoComp,
		vServ, ded, desc, base, num.DecOuZero(l.AliquotaISS), iss, retidoISS, impJSON, retido, liquido,
		l.Chave, l.NumeroNFSe, l.ProcessadaEm, string(a.Conteudo), token.Novo(), buscaNota(n)+" "+l.Chave, authctx.Atual(ctx).AtorID(), v)
	if err != nil {
		return uuid.Nil, false, err
	}
	return id, false, audit.Log(ctx, tx, "nota_servico", id, "importada", map[string]any{"arquivo": a.Nome, "chave": l.Chave})
}

func valorSeHouver(s string) string {
	if d := num.DecOuZero(s); d.IsPositive() {
		return d.StringFixed(2)
	}
	return ""
}

func nilSeVazio(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}
