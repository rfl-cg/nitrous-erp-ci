// Componentes de edição/modal da visão padrão de Vendas › Rotas de visita (`/vendas/rotas-visita`).
// Carregados sob demanda por `RotasVisita.tsx` para manter o chunk de entrada da rota dentro do teto de 9 KB gzip.
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { Button, Modal } from "../../ui/ui";
import { AcoesDaOrdem, ancoraInvalida, BuscaDaCarteira, CamposDaAncora, CamposDaRota, CamposDosAjustes, ClientesDaCarteira, FiltrosDaCarteira, MapaDaAncora, OrdemDaVisita } from "./rotas-visita-partes";
import { useAjustesRotas, useAncoraCliente, useClientesParaRotaQuery, tempoRotaTexto, useMontarRota, type ConfigRotas as Config, type RotaVisitaDet as Rota, type VisitaReg as Visita } from "./rotas-visita-dados";

export function AncoraModal({ cliente, visita, cfg, onFechar }: { cliente: { id: string; nome: string; lat?: number | null; lng?: number | null; raio_m?: number | null } | null; visita?: Visita; cfg: Config; onFechar: () => void }) {
  const a = useAncoraCliente(cliente, visita, onFechar);
  if (!cliente) return null;
  return (
    <Modal open onClose={onFechar} title={`Ponto de ${cliente.nome}`} wide footer={<><button type="button" className="btn" onClick={onFechar}>Cancelar</button><Button className="primary" carregando={a.salvar.isPending} disabled={ancoraInvalida(a)} onClick={() => a.salvar.mutate()} data-testid="ancora-salvar">Salvar ponto</Button></>}>
      <div className="rv-anc" data-testid="ancora-modal">
        <MapaDaAncora a={a} cfg={cfg} visita={visita} altura={300} />
        <div className="rv-anc-c"><CamposDaAncora a={a} cfg={cfg} /></div>
      </div>
    </Modal>
  );
}

export function MontarRota({ rota, cfg, onFechar }: { rota: Rota | null; cfg: Config; onFechar: () => void }) {
  const m = useMontarRota(rota, onFechar);
  const vends = useFuncionariosOpcoes();
  const clientes = useClientesParaRotaQuery(m.vend, m.q, m.bairro, m.semCompra, m.risco);
  return (
    <div className="rv-montar" data-testid="rotas-montar">
      <ErroOpcoes q={vends} oque={OQUE.vendedores} />
      <div className="toolbar">
        <CamposDaRota m={m} vendedores={vends.data ?? []} rota={rota} larguraSemanas={56} />
      </div>
      <div className="rv-duas rv-montar-g">
        <div className="card rv-cart">
          <h3>Carteira do vendedor <small>{m.escolhidos.length} {m.escolhidos.length === 1 ? "escolhido" : "escolhidos"}</small></h3>
          {!m.vend ? <p className="muted">Selecione o vendedor para ver os clientes da carteira.</p> : (
            <>
              <div className="rv-filtros">
                <BuscaDaCarteira m={m} bairros={clientes.data?.bairros ?? []} />
                <FiltrosDaCarteira m={m} />
              </div>
              <ClientesDaCarteira m={m} consulta={clientes} />
            </>
          )}
        </div>
        <div className="card rv-ord">
          <h3>Ordem da visita <small>{tempoRotaTexto(m.km, m.escolhidos) ?? `${m.escolhidos.length} paradas`}</small></h3>
          <div className="rv-ord-b">
            <AcoesDaOrdem m={m} />
          </div>
          <OrdemDaVisita m={m} cfg={cfg} />
          <div className="rv-ord-b">
            <button type="button" className="btn" onClick={onFechar}>Cancelar</button>
            <Button className="primary" carregando={m.salvar.isPending} disabled={!m.pronto} onClick={() => m.salvar.mutate()} data-testid="rota-salvar">Salvar rota</Button>
          </div>
        </div>
      </div>
      <AncoraModal cliente={m.ancora} cfg={cfg} onFechar={() => { m.setAncora(null); void m.atualizarPontos(); }} />
    </div>
  );
}

export function Ajustes({ cfg, onFechar }: { cfg: Config; onFechar: () => void }) {
  const a = useAjustesRotas(cfg, onFechar);
  return (
    <Modal open onClose={onFechar} title="Ajustes das rotas de visita" footer={<><button type="button" className="btn" onClick={onFechar}>Cancelar</button><Button className="primary" carregando={a.salvar.isPending} onClick={() => a.salvar.mutate()} data-testid="ajustes-salvar">Salvar</Button></>}>
      <div className="rv-ajustes">
        <CamposDosAjustes a={a} />
      </div>
    </Modal>
  );
}
