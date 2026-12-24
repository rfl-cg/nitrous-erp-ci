package nfse

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sync"

	"nitrous/api/internal/fiscal"
)

// Simulado nunca acessa a rede nem usa A1. Todos os retornos e XMLs estão marcados
// sem validade fiscal. A instância mantém documentos em memória, com concorrência segura.
type Simulado struct {
	mu    sync.Mutex
	notas map[string]fiscal.RetornoNFSe
	dps   map[string]string
	// leiautes guarda em que versão cada chave foi enviada.
	leiautes map[string]string
}

var _ fiscal.EmissorNFSe = (*Simulado)(nil)

func copiar(r fiscal.RetornoNFSe) fiscal.RetornoNFSe {
	r.XML = append([]byte(nil), r.XML...)
	r.XMLEvento = append([]byte(nil), r.XMLEvento...)
	r.Erros = append([]fiscal.ErroNFSe(nil), r.Erros...)
	r.Alertas = append([]fiscal.ErroNFSe(nil), r.Alertas...)
	return r
}
func (s *Simulado) emitir(n fiscal.DPS) (fiscal.RetornoNFSe, error) {
	xml, id, err := GerarDPS(n)
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	if s.notas == nil {
		s.notas = map[string]fiscal.RetornoNFSe{}
		s.dps = map[string]string{}
		s.leiautes = map[string]string{}
	}
	versao := LeiauteDoXML(xml)
	if s.dps[id] != "" {
		return fiscal.RetornoNFSe{Simulado: true, IdDPS: id, Erros: []fiscal.ErroNFSe{{Codigo: "SIM_DUPLICADA", Descricao: "DPS já emitida no simulador; consulte pelo identificador"}}}, nil
	}
	if n.Substituicao != nil {
		original, ok := s.notas[n.Substituicao.Chave]
		if !ok || original.IdEvento != "" {
			return fiscal.RetornoNFSe{}, fmt.Errorf("simulado: nota original inexistente ou já cancelada")
		}
		if s.leiautes[n.Substituicao.Chave] != versao {
			return fiscal.RetornoNFSe{}, fmt.Errorf("simulado: a substituta precisa sair no leiaute %s da original", s.leiautes[n.Substituicao.Chave])
		}
		original.IdEvento = "SIM_SUBSTITUICAO"
		original.XMLEvento = []byte(`<evento simulado="true">Cancelamento por substituição sem validade fiscal</evento>`)
		s.notas[n.Substituicao.Chave] = original
	}
	hash := sha256.Sum256([]byte(id))
	chave := "000000"
	for i := 0; i < 44; i++ {
		chave += fmt.Sprint(int(hash[i%len(hash)]) % 10)
	}
	atributo := "" // a raiz só diz a versão no 1.02; sem ela vale o 1.01, como antes
	if versao == Versao102 {
		atributo = ` versao="` + versao + `"`
	}
	r := fiscal.RetornoNFSe{Simulado: true, IdDPS: id, Chave: chave, XML: []byte(`<NFSe xmlns="` + Namespace + `"` + atributo + ` simulado="true"><infNFSe Id="NFS` + chave + `">` + string(xml) + `</infNFSe></NFSe>`)}
	s.dps[id] = chave
	s.leiautes[chave] = versao
	s.notas[chave] = r
	return copiar(r), nil
}
func (s *Simulado) Emitir(ctx context.Context, n fiscal.DPS) (fiscal.RetornoNFSe, error) {
	if err := ctx.Err(); err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.emitir(n)
}
func (s *Simulado) Consultar(ctx context.Context, chave string) (fiscal.RetornoNFSe, error) {
	if err := ctx.Err(); err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.notas[chave]
	if !ok {
		return fiscal.RetornoNFSe{}, fmt.Errorf("simulado: NFS-e não encontrada")
	}
	return copiar(r), nil
}
func (s *Simulado) ConsultarDPS(ctx context.Context, id string) (fiscal.RetornoNFSe, error) {
	if err := ctx.Err(); err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.notas[s.dps[id]]
	if !ok {
		// Como a Sefin: resposta com código, não erro de transporte.
		return fiscal.RetornoNFSe{Simulado: true, IdDPS: id, Erros: []fiscal.ErroNFSe{{Codigo: "SIM_DPS_NAO_ENCONTRADA", Descricao: "DPS não encontrada no simulador"}}}, nil
	}
	return copiar(r), nil
}
func (s *Simulado) Cancelar(ctx context.Context, ev fiscal.CancelamentoNFSe) (fiscal.RetornoNFSe, error) {
	if err := ctx.Err(); err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	if _, _, err := GerarCancelamento(fiscal.Homologacao, ev); err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.notas[ev.Chave]
	if !ok || r.IdEvento != "" {
		return fiscal.RetornoNFSe{}, fmt.Errorf("simulado: NFS-e inexistente ou já cancelada")
	}
	if v, _ := versaoDe(ev.Leiaute); v != s.leiautes[ev.Chave] {
		return fiscal.RetornoNFSe{}, fmt.Errorf("simulado: o cancelamento precisa ir no leiaute %s da nota", s.leiautes[ev.Chave])
	}
	r.IdEvento = "SIM_CANCELAMENTO"
	r.XMLEvento = []byte(`<evento simulado="true">Cancelamento sem validade fiscal</evento>`)
	s.notas[ev.Chave] = r
	return copiar(r), nil
}
func (s *Simulado) Substituir(ctx context.Context, n fiscal.DPS, sub fiscal.SubstituicaoNFSe) (fiscal.RetornoNFSe, error) {
	if n.Substituicao != nil {
		return fiscal.RetornoNFSe{}, fmt.Errorf("DPS já contém substituição")
	}
	n.Substituicao = &sub
	return s.Emitir(ctx, n)
}
func (s *Simulado) BaixarXML(ctx context.Context, chave string) ([]byte, error) {
	r, err := s.Consultar(ctx, chave)
	return r.XML, err
}
func (s *Simulado) BaixarDANFSe(ctx context.Context, _ string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, ErrDANFSeIndisponivel
}

// NoLeiaute é o emissor simulado (ou o dublê de teste) no endereço de um leiaute: como o cliente real, só envia documentos daquela
// versão, e consultar pelo endereço errado uma nota falha.
func NoLeiaute(e fiscal.EmissorNFSe, leiaute string) fiscal.EmissorNFSe {
	v, _ := versaoDe(leiaute)
	return noLeiaute{e, v}
}

type noLeiaute struct {
	fiscal.EmissorNFSe
	leiaute string
}

func (e noLeiaute) confere(leiaute string) error {
	if v, err := versaoDe(leiaute); err != nil || v != e.leiaute {
		return fmt.Errorf("simulado: documento de outro leiaute no endereço do %s", e.leiaute)
	}
	return nil
}

func (e noLeiaute) conferido(r fiscal.RetornoNFSe, err error) (fiscal.RetornoNFSe, error) {
	if err == nil && len(r.XML) > 0 {
		err = e.confere(LeiauteDoXML(r.XML))
	}
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	return r, nil
}

func (e noLeiaute) Emitir(ctx context.Context, n fiscal.DPS) (fiscal.RetornoNFSe, error) {
	if err := e.confere(n.Leiaute); err != nil {
		return fiscal.RetornoNFSe{}, ErroAntesDoEnvio{err}
	}
	return e.EmissorNFSe.Emitir(ctx, n)
}

func (e noLeiaute) Substituir(ctx context.Context, n fiscal.DPS, sub fiscal.SubstituicaoNFSe) (fiscal.RetornoNFSe, error) {
	if err := e.confere(n.Leiaute); err != nil {
		return fiscal.RetornoNFSe{}, ErroAntesDoEnvio{err}
	}
	return e.EmissorNFSe.Substituir(ctx, n, sub)
}

func (e noLeiaute) Cancelar(ctx context.Context, ev fiscal.CancelamentoNFSe) (fiscal.RetornoNFSe, error) {
	if err := e.confere(ev.Leiaute); err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	return e.EmissorNFSe.Cancelar(ctx, ev)
}

func (e noLeiaute) Consultar(ctx context.Context, chave string) (fiscal.RetornoNFSe, error) {
	return e.conferido(e.EmissorNFSe.Consultar(ctx, chave))
}

func (e noLeiaute) ConsultarDPS(ctx context.Context, id string) (fiscal.RetornoNFSe, error) {
	return e.conferido(e.EmissorNFSe.ConsultarDPS(ctx, id))
}
