import { msgErro } from "../../lib/erro";
import { ArrowsClockwise, FlowArrow, Info, Package, Receipt, Tag } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSearch } from "@tanstack/react-router";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import type { Schemas } from "@nitrous/api-client";
import { api, useCan } from "../../lib/session";
import { Button, Empty, Input, Select, Spinner, Switch as SwitchBase, useToast } from "../../ui/ui";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { haTempoNunca } from "../../lib/datas";
import { CanaisPagina, type Conta, DICA_NFE, DICA_PAUSAR_ZERO, MarcaCanal, NOME_CANAL, Selo, ehLojaPropria, rotuloStatus, useContas } from "./comum";
import { digits } from "../../lib/format";

// CV-06: aba «Configurações», por conta: preço, estoque, mapa de status → situação da venda, nota fiscal e sincronização.
// Nada vai ao canal daqui: salvar só muda as regras; o envio acontece pela sincronização.

type CfgPreco = Schemas["RegrasPrecoCanal"];
type CfgEstoque = Schemas["RegrasEstoqueCanal"];
type MapaLinha = { status_canal: string; situacao_id?: string; situacao_nome?: string; padrao_nome?: string; usa_padrao?: boolean };
type CfgFiscal = Schemas["FiscalPedidosCanal"];

/** Interruptor que não muda nada para quem só pode ver (a tela é visível com canais.ver; salvar exige canais.configurar). */
function Switch({ checked, onChange, label, disabled }: { checked: boolean; onChange: (v: boolean) => void; label: string; disabled?: boolean }) {
  return <SwitchBase checked={checked} onChange={(v) => { if (!disabled) onChange(v); }} label={label} />;
}

function Linha({ titulo, dica, children }: { titulo: ReactNode; dica?: ReactNode; children: ReactNode }) {
  return (
    <div className="cv-cfg-linha">
      <div className="cv-cfg-tx"><b>{titulo}</b>{dica && <small>{dica}</small>}</div>
      <div className="cv-cfg-ctl">{children}</div>
    </div>
  );
}

function Percentual({ valor, onChange, rotulo, disabled }: { valor: string; onChange: (v: string) => void; rotulo: string; disabled?: boolean }) {
  return <div className="cv-sufixo"><Input kind="decimal" className="mini" value={valor} onChange={(e) => onChange(e.target.value.replace(/[^\d.,-]/g, ""))} aria-label={rotulo} disabled={disabled} /><span aria-hidden>%</span></div>;
}

function ConfigConta({ conta }: { conta: Conta }) {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const editar = can("canais.configurar");
  const cfg = useQuery({ queryKey: ["canais", "config", conta.id], queryFn: () => api.call(api.client.GET("/canais/contas/{id}/config", { params: { path: { id: conta.id } } })) });
  const ped = useQuery({ queryKey: ["canais", "config-pedidos", conta.id], queryFn: () => api.call(api.client.GET("/canais/contas/{id}/config-pedidos", { params: { path: { id: conta.id } } })) });
  const tabelas = useQuery({ queryKey: ["tabelas-preco"], queryFn: () => api.call(api.client.GET("/tabelas-preco")), staleTime: 60_000 });
  const situacoes = useQuery({ queryKey: ["situacoes-venda"], queryFn: () => api.call(api.client.GET("/situacoes-pedido", { params: { query: { etapa: "venda" } } })), staleTime: 60_000 });
  const [preco, setPreco] = useState<CfgPreco>({ ajuste_pct: "", margem_minima_pct: "" });
  const [estoque, setEstoque] = useState<CfgEstoque>({ regra: "compartilhado", pausar_a_zero: false });
  const [mapa, setMapa] = useState<MapaLinha[]>([]);
  const [fiscal, setFiscal] = useState<CfgFiscal | null>(null);
  const [base, setBase] = useState("");
  const estado = useMemo(() => JSON.stringify({ preco, estoque, mapa, fiscal }), [preco, estoque, mapa, fiscal]);
  useEffect(() => {
    if (!cfg.data || !ped.data) return;
    setPreco(cfg.data.preco);
    setEstoque(cfg.data.estoque);
    setMapa(ped.data.status_mapa as MapaLinha[]);
    setFiscal(ped.data.fiscal as CfgFiscal);
    // a base de comparação é o que o servidor devolveu, para «Alterações não salvas» acender só quando algo muda
    setBase(JSON.stringify({ preco: cfg.data.preco, estoque: cfg.data.estoque, mapa: ped.data.status_mapa, fiscal: ped.data.fiscal }));
  }, [cfg.data, ped.data]);
  const sujo = !!base && estado !== base;
  const salvar = useMutation({
    mutationFn: async () => {
      await api.call(api.client.PUT("/canais/contas/{id}/config", { params: { path: { id: conta.id } }, body: { preco, estoque } }));
      await api.call(api.client.PUT("/canais/contas/{id}/config-pedidos", { params: { path: { id: conta.id } }, body: { fiscal: fiscal!, status_mapa: mapa.map((m) => ({ status_canal: m.status_canal, situacao_id: m.usa_padrao ? undefined : m.situacao_id })) } }));
    },
    onSuccess: () => { toast("Configurações salvas."); qc.invalidateQueries({ queryKey: ["canais"] }); },
    onError: (e) => toast(msgErro(e)),
  });
  const sincronizar = useMutation({
    mutationFn: () => api.call(api.client.POST("/canais/contas/{id}/ressincronizar", { params: { path: { id: conta.id } } })),
    onSuccess: (r) => toast(`Ressincronização solicitada: ${r.anuncios} anúncios na fila de estoque e preço.`),
    onError: (e) => toast(msgErro(e)),
  });
  if (cfg.isLoading || ped.isLoading || !fiscal) return cfg.isError || ped.isError ? <Empty title="Não foi possível carregar as configurações" text="Tente novamente em instantes." /> : <Spinner />;
  const regraReservado = estoque.regra === "reservado";
  // gestaoclick-63: sem tabela escolhida, a conta de uma loja com preço próprio parte dele (o servidor decide em canais.precoDoItem)
  const daLoja = tabelas.data?.find((t) => t.preco_da_loja && t.ativo && t.lojas.includes(conta.loja_id));
  return (
    <>
      <div className="cv-cfg-grid">
        <section className="cv-cartao" data-testid="cfg-preco">
          <h3><Tag className="ic" />Preço</h3>
          <p className="cv-muted">O canal tem tarifa e frete próprios. O preço parte de uma tabela do Nitrous mais um ajuste, e a margem mínima impede preço com prejuízo.</p>
          <Linha titulo="Tabela de preço de origem" dica={daLoja ? `Sem tabela selecionada, é usado o preço da loja desta conta (${daLoja.nome}).` : "Sem tabela selecionada, é usado o preço de venda do produto."}>
            <Select value={preco.tabela_id ?? ""} onChange={(e) => setPreco({ ...preco, tabela_id: e.target.value || undefined })} placeholder={daLoja ? "Preço da loja da conta" : "Preço de venda do produto"} options={(tabelas.data ?? []).filter((t) => t.ativo).map((t) => ({ value: t.id, label: t.nome }))} disabled={!editar} aria-label="Tabela de preço" />
            <ErroOpcoes q={tabelas} oque="as tabelas de preço" />
          </Linha>
          <Linha titulo={<>Ajuste no {NOME_CANAL[conta.canal] ?? "canal"}</>} dica="Adicionado ao preço-base para cobrir a tarifa do canal.">
            <Percentual valor={preco.ajuste_pct ?? ""} onChange={(v) => setPreco({ ...preco, ajuste_pct: v })} rotulo="Ajuste do canal (%)" disabled={!editar} />
          </Linha>
          <Linha titulo="Arredondar para terminar em ,90" dica="R$ 312,40 vira R$ 312,90."><Switch disabled={!editar} checked={!!preco.arredondar_90} onChange={(v) => setPreco({ ...preco, arredondar_90: v })} label="Arredondar para ,90" /></Linha>
          <Linha titulo="Margem mínima" dica="Sobre o custo do produto. Abaixo disso o preço não é enviado e a falha aparece na atividade. Zero desativa.">
            <Percentual valor={preco.margem_minima_pct ?? ""} onChange={(v) => setPreco({ ...preco, margem_minima_pct: v })} rotulo="Margem mínima (%)" disabled={!editar} />
          </Linha>
          <Linha titulo="Enviar o preço quando a tabela for alterada" dica="Desativado: apenas ao solicitar «Reenviar preço» no anúncio."><Switch disabled={!editar} checked={!!preco.enviar_automatico} onChange={(v) => setPreco({ ...preco, enviar_automatico: v })} label="Enviar preço automaticamente" /></Linha>
        </section>

        <section className="cv-cartao" data-testid="cfg-estoque">
          <h3><Package className="ic" />Estoque</h3>
          <p className="cv-muted">Toda alteração de saldo no Nitrous (venda, compra, ajuste, transferência) chega ao canal em instantes. O saldo inteiro é enviado a cada anúncio vinculado ao produto, menos a reserva de segurança.</p>
          <Linha titulo="Loja de origem do saldo" dica="Cada conta atende uma loja."><b>{conta.loja_nome}</b></Linha>
          <Linha titulo="Regra do estoque" dica="Compartilhado: o canal considera o saldo disponível menos a reserva. Reservado: uma quantidade fixa por anúncio, que não varia com o saldo.">
            <div className="cv-radios" role="radiogroup" aria-label="Regra do estoque">
              {(["compartilhado", "reservado"] as const).map((r) => <label key={r} className={`cv-radio ${estoque.regra === r ? "on" : ""}`}><input type="radio" name="regra" checked={estoque.regra === r} onChange={() => setEstoque({ ...estoque, regra: r })} disabled={!editar} />{r === "compartilhado" ? "Compartilhado" : "Reservado"}</label>)}
            </div>
          </Linha>
          <Linha titulo="Reserva de segurança" dica={regraReservado ? "Na regra reservada, a quantidade vem de cada anúncio." : "Unidades que nunca são enviadas ao canal (cobrem a venda de balcão no mesmo instante)."}>
            <div className="cv-sufixo"><Input kind="inteiro" className="mini" value={String(estoque.reserva_seguranca ?? 0)} onChange={(e) => setEstoque({ ...estoque, reserva_seguranca: Number(digits(e.target.value)) || 0 })} aria-label="Reserva de segurança" disabled={!editar} /><span aria-hidden>un.</span></div>
          </Linha>
          <Linha titulo="Pausar o anúncio quando o saldo zerar" dica={DICA_PAUSAR_ZERO[conta.canal] ?? DICA_PAUSAR_ZERO.ml}><Switch disabled={!editar} checked={!!estoque.pausar_a_zero} onChange={(v) => setEstoque({ ...estoque, pausar_a_zero: v })} label="Pausar a zero" /></Linha>
        </section>

        <section className="cv-cartao cv-larga" data-testid="cfg-mapa">
          <h3><FlowArrow className="ic" />Status do canal → situação da venda</h3>
          <p className="cv-muted">Cada alteração no canal move a venda para a situação selecionada, com as automações da situação (baixar estoque, financeiro, nota).</p>
          <div className="cv-mapa">
            {mapa.map((m, i) => (
              <div className="cv-mapa-linha" key={m.status_canal} data-testid="cfg-mapa-linha">
                <span className="cv-mapa-st">{rotuloStatus(m.status_canal)}</span>
                <Select
                  value={m.usa_padrao ? "" : m.situacao_id ?? ""}
                  onChange={(e) => setMapa(mapa.map((x, j) => (j === i ? { ...x, situacao_id: e.target.value || undefined, usa_padrao: !e.target.value } : x)))}
                  placeholder={m.padrao_nome ? `Padrão: ${m.padrao_nome}` : m.usa_padrao ? "Sem situação com este papel" : "Padrão: do sistema"}
                  options={(situacoes.data ?? []).map((s) => ({ value: s.id, label: s.nome }))}
                  disabled={!editar}
                  aria-label={`Situação para ${rotuloStatus(m.status_canal)}`}
                />
              </div>
            ))}
          </div>
          <ErroOpcoes q={situacoes} oque="as situações de venda" />
        </section>

        <section className="cv-cartao" data-testid="cfg-fiscal">
          <h3><Receipt className="ic" />Nota fiscal e intermediador</h3>
          <p className="cv-muted">{ehLojaPropria(conta.canal) ? `A ${NOME_CANAL[conta.canal]} é a loja do próprio vendedor: a NF-e é emitida sem intermediador e não retorna à plataforma. Emita em lote na aba Pedidos dos canais.` : "Venda por marketplace exige o intermediador na NF-e. O Nitrous o preenche automaticamente a partir do canal do pedido."}</p>
          {!ehLojaPropria(conta.canal) && <Linha titulo="Informar o intermediador na NF-e" dica="Grupo do intermediador e indicador de presença «internet», como a SEFAZ exige."><Switch disabled={!editar} checked={fiscal.informar_intermediador} onChange={(v) => setFiscal({ ...fiscal, informar_intermediador: v })} label="Informar intermediador" /></Linha>}
          {!ehLojaPropria(conta.canal) && <Linha titulo="Intermediador do canal" dica="Criado automaticamente na primeira importação e editável em Fiscal › Impostos e certificado.">{fiscal.intermediador_nome ? <b>{fiscal.intermediador_nome}</b> : <span className="muted">Criado no primeiro pedido</span>}</Linha>}
          <Linha titulo="Emitir a NF-e automaticamente quando a venda for concretizada" dica="Desativado (padrão): a emissão é feita individualmente ou em lote, na aba Pedidos dos canais."><Switch disabled={!editar} checked={fiscal.emissao_automatica} onChange={(v) => setFiscal({ ...fiscal, emissao_automatica: v })} label="Emissão automática" /></Linha>
          {fiscal.emissao_automatica && <div className="cv-callout aviso" role="note"><Info className="ic" /><div>Com a emissão automática, toda venda concretizada gera NF-e na SEFAZ sem conferência. Confira os dados fiscais da loja antes de ativar.</div></div>}
          {!ehLojaPropria(conta.canal) && <Linha titulo="Enviar a NF-e ao canal depois de autorizada" dica={DICA_NFE[conta.canal] ?? DICA_NFE.ml}><Switch disabled={!editar} checked={fiscal.enviar_nfe_ao_canal} onChange={(v) => setFiscal({ ...fiscal, enviar_nfe_ao_canal: v })} label="Enviar ao canal" /></Linha>}
        </section>

        <section className="cv-cartao" data-testid="cfg-sync">
          <h3><ArrowsClockwise className="ic" />Sincronização</h3>
          <p className="cv-muted">O canal envia notificações; a consulta periódica evita perdas se uma notificação falhar. Os intervalos são fixos no sistema.</p>
          <Linha titulo="Notificações do canal" dica="Pedidos e anúncios são recebidos imediatamente."><Selo tom={conta.situacao === "conectada" ? "ok" : "cancel"}>{conta.situacao === "conectada" ? "Ativas" : "Paradas"}</Selo></Linha>
          <Linha titulo="Última sincronização">{haTempoNunca(conta.ultima_sync_em)}</Linha>
          <Linha titulo="Ressincronizar tudo" dica="Refaz a lista de anúncios no canal e reenvia estoque e preço de todos os anúncios vinculados.">
            {can("canais.anuncios.editar") && conta.situacao === "conectada" ? <Button className="sm" carregando={sincronizar.isPending} onClick={() => sincronizar.mutate()} data-testid="cfg-ressincronizar">Ressincronizar</Button> : <span className="muted">—</span>}
          </Linha>
        </section>
      </div>
      {editar && sujo && (
        <div className="savebar cv-savebar" role="region" aria-label="Salvar configurações" data-testid="cfg-savebar">
          <span className="muted">Alterações não salvas</span>
          <button className="btn sm" onClick={() => { const b = JSON.parse(base) as { preco: CfgPreco; estoque: CfgEstoque; mapa: MapaLinha[]; fiscal: CfgFiscal }; setPreco(b.preco); setEstoque(b.estoque); setMapa(b.mapa); setFiscal(b.fiscal); }}>Descartar</button>
          <Button className="primary sm" carregando={salvar.isPending} onClick={() => salvar.mutate()} data-testid="cfg-salvar">Salvar configurações</Button>
        </div>
      )}
    </>
  );
}

export function ConfiguracoesCanais() {
  const can = useCan();
  const busca = useSearch({ strict: false }) as { conta?: string };
  const contas = useContas(can("canais.ver"));
  const lista = (contas.data ?? []).filter((c) => c.situacao !== "desconectada");
  const [escolhida, setEscolhida] = useState(busca.conta ?? "");
  const conta = lista.find((c) => c.id === escolhida) ?? lista[0];
  return (
    <CanaisPagina titulo="Configurações" perm="canais.ver">
      {contas.isLoading ? <Spinner /> : !conta && estadoDaLista(contas, false) === "erro" ? <ErroCarregar q={contas} oque="as contas dos canais" /> : !conta ? (
        <Empty title="Nenhuma conta conectada" text="Conecte uma conta na aba Canais conectados para configurar preço, estoque, status e nota fiscal." />
      ) : (
        <>
          {lista.length > 1 && (
            <div className="cv-barra">
              <Select value={conta.id} onChange={(e) => setEscolhida(e.target.value)} options={lista.map((c) => ({ value: c.id, label: `${NOME_CANAL[c.canal] ?? c.canal} · ${c.apelido}` }))} aria-label="Conta a configurar" data-testid="cfg-conta" />
            </div>
          )}
          <div className="cv-cfg-conta"><MarcaCanal canal={conta.canal} /><b>{NOME_CANAL[conta.canal] ?? conta.canal} · {conta.apelido}</b></div>
          <ConfigConta key={conta.id} conta={conta} />
        </>
      )}
    </CanaisPagina>
  );
}
