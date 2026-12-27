package notasservico

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/nfse"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

func TestLeiauteDaLojaPorAmbiente(t *testing.T) {
	for _, c := range []struct {
		cfg                   ConfigNFSe
		producao, homologacao string
	}{
		{ConfigNFSe{}, "1.01", "1.01"},
		{ConfigNFSe{Leiaute102Homologacao: true}, "1.01", "1.02"},
		{ConfigNFSe{Leiaute102Producao: true}, "1.02", "1.01"},
	} {
		if p, h := c.cfg.leiaute(int(fiscal.Producao)), c.cfg.leiaute(int(fiscal.Homologacao)); p != c.producao || h != c.homologacao {
			t.Errorf("%+v: %s %s", c.cfg, p, h)
		}
	}
}

func TestRecusaIBSCBS102(t *testing.T) {
	completo := &fiscal.PessoaNFSe{Endereco: &fiscal.Endereco{}}
	for _, indOp := range []string{"020101", "020201", "020202", "020301", "020401"} {
		if msg := recusaIBSCBS102("010701", indOp, completo); !strings.Contains(msg, "E0932") {
			t.Errorf("%s devia pedir o grupo do imóvel: %q", indOp, msg)
		}
		if msg := recusaIBSCBS102("070201", indOp, completo); msg != "" {
			t.Errorf("construção com %s: %s", indOp, msg)
		}
	}
	for _, indOp := range []string{"100301", "010103", "010106"} {
		if !strings.Contains(recusaIBSCBS102("010701", indOp, nil), "E0239") {
			t.Errorf("%s devia exigir o tomador com endereço", indOp)
		}
		if msg := recusaIBSCBS102("010701", indOp, completo); msg != "" {
			t.Errorf("tomador completo com %s: %s", indOp, msg)
		}
	}
	// no 1.02 o tpOper só é exigido com tpEnteGov, que o sistema não envia
	if msg := recusaIBSCBS102("250501", "010101", completo); msg != "" {
		t.Errorf("sem tpOper: %s", msg)
	}
}

// Anexo I 1.02, E0855: «É obrigatório declarar informações de IBS/CBS quando a data de competência for igual ou posterior a
// 01/10/2026», rejeição; o leiaute diz que o optante do Simples só é obrigado a partir de 2027. A nota é recusada antes do envio e o
// aviso diz o que fazer.
func TestAvisoIBSCBSObrigatorioNo102(t *testing.T) {
	s := &Service{}
	nota := NotaServico{Ambiente: int(fiscal.Homologacao), Competencia: "2026-10-01"}
	normal := ConfigNFSe{Regime: "normal", Leiaute102Homologacao: true}
	sn := ConfigNFSe{Regime: "sn", Leiaute102Homologacao: true}
	de := func(competencia string) NotaServico { n := nota; n.Competencia = competencia; return n }
	for _, c := range []struct {
		n   NotaServico
		cfg ConfigNFSe
	}{{nota, normal}, {de("2027-01-01"), sn}, {de("2027-01-01"), ConfigNFSe{Regime: "mei", Leiaute102Homologacao: true}}} {
		a := s.avisoEscolhaIBSCBS(t.Context(), c.n, c.cfg)
		if len(a) != 1 || !strings.Contains(a[0], "E0855") || !strings.Contains(a[0], "IBS/CBS na NFS-e de produção") || !strings.Contains(a[0], "desligue o leiaute 1.02") {
			t.Errorf("%s %s: %v", c.n.Competencia, c.cfg.Regime, a)
		}
	}
	// A substituta segue o leiaute da original: desligar a chave não a ajuda.
	troca := nota
	troca.Substitui = &NotaServicoLigada{}
	if a := s.avisoEscolhaIBSCBS(t.Context(), troca, normal); len(a) != 1 || strings.Contains(a[0], "desligue o leiaute") {
		t.Errorf("substituta: %v", a)
	}
	for _, c := range []struct {
		n   NotaServico
		cfg ConfigNFSe
	}{{de("2026-09-30"), normal}, {de("2026-12-31"), sn}, {nota, ConfigNFSe{Regime: "normal"}}} {
		if a := s.avisoEscolhaIBSCBS(t.Context(), c.n, c.cfg); len(a) != 0 {
			t.Errorf("%s %+v: %v", c.n.Competencia, c.cfg, a)
		}
	}
}

// natureza-56: a chave de teste só alcança a homologação; a nota de produção segue o modo da loja.
func TestEnviaIBSCBSSoAHomologacaoUsaAChaveDeTeste(t *testing.T) {
	teste := ConfigNFSe{IBSCBSHomologacao: true}
	if !teste.enviaIBSCBS(int(fiscal.Homologacao)) || teste.enviaIBSCBS(int(fiscal.Producao)) {
		t.Error("a chave de homologação vale só na homologação")
	}
	emitir := ConfigNFSe{ConfigNFSeDados: ConfigNFSeDados{IBSCBSModo: "emitir"}}
	if !emitir.enviaIBSCBS(int(fiscal.Homologacao)) || !emitir.enviaIBSCBS(int(fiscal.Producao)) {
		t.Error("«emitir» continua valendo nos dois ambientes")
	}
}

// Com a referência oficial do banco: o grupo do 1.02 passa no XSD 1.02 nos dois ambientes; isenção e imunidade vão sem cIndOp.
func TestIBSCBSDPS102ComOGrupo(t *testing.T) {
	urls := dbtest.Ambiente()
	dbtest.Travar(t, urls.Admin)
	if err := db.Migrate(t.Context(), urls.Admin, migrations.FS); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), urls.App)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	banco := &db.DB{App: pool}
	s := NewService(banco, notas.NewService(banco, nil, nil, nil), true)

	ref, err := s.fiscal.ReferenciaRTC(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for cst, quer := range map[string]bool{"000": true, "200": true, "400": false, "410": false} {
		if tem := ref.TemGrupoValores(cst, "2026-12-23"); tem != quer {
			t.Errorf("CST %s: %v, queria %v", cst, tem, quer)
		}
	}

	dh := time.Date(2026, 12, 23, 12, 0, 0, 0, time.FixedZone("BRT", -10800))
	tomador := &fiscal.PessoaNFSe{Documento: "12345678909", Nome: "TOMADOR TESTE", Email: "tomador@nitrous.test",
		Endereco: &fiscal.Endereco{CodigoMunicipio: "3550308", CEP: "01001000", Logradouro: "Rua de Teste", Numero: "1", Bairro: "Centro"}}
	cfg := ConfigNFSe{Regime: "normal", IBSCBSProducao: true, Leiaute102Homologacao: true, Leiaute102Producao: true}
	for _, amb := range []fiscal.Ambiente{fiscal.Producao, fiscal.Homologacao} {
		nota := NotaServico{Ambiente: int(amb), NBS: "115021000", CodigoTributacao: "010701"}
		if _, err := s.ibscbsDPS(t.Context(), cfg, nota, dh, nil); err == nil || !strings.Contains(err.Error(), "E0239") {
			t.Fatalf("sem tomador: %v", err)
		}
		g, err := s.ibscbsDPS(t.Context(), cfg, nota, dh, tomador)
		if err != nil {
			t.Fatal(err)
		}
		d := fiscal.DPS{Ambiente: amb, Leiaute: cfg.leiaute(int(amb)), Serie: 1, Numero: 1, Emissao: dh, Competencia: dh, MunicipioEmissao: "3550308",
			Prestador: fiscal.PrestadorNFSe{PessoaNFSe: fiscal.PessoaNFSe{Documento: "12345678000195", InscricaoMunicipal: "123", Nome: "PRESTADOR TESTE"}, Regime: regimeNFSe(cfg)},
			Tomador:   tomador,
			Servico:   fiscal.ServicoNFSe{CodigoTributacaoNacional: nota.CodigoTributacao, NBS: nota.NBS, Descricao: "Serviço de teste", MunicipioPrestacao: "3550308"},
			Valores:   fiscal.ValoresNFSe{Servicos: "100.00", NaoInformarTributos: true}, ISSQN: fiscal.ISSQNNFSe{Tributacao: 1, Retencao: 1, Aliquota: "2.00"}, IBSCBS: g}
		b, _, err := nfse.GerarDPS(d)
		if err != nil {
			t.Fatal(err)
		}
		if err := nfse.ValidarXSD(t.Context(), amb, "DPS_v1.02.xsd", b, ""); err != nil {
			t.Fatalf("XSD 1.02 %v: %v\n%s", amb, err, b)
		}
		if !strings.Contains(string(b), "<cIndOp>100301</cIndOp>") || !strings.Contains(string(b), "<finNFSe>0</finNFSe>") {
			t.Fatalf("grupo no XML: %s", b)
		}
	}
}
