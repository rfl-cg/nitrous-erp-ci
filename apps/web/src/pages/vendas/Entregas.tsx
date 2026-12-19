import type { Schemas } from "@nitrous/api-client";
import { ArrowDown, ArrowUp, CalendarBlank, Columns, Gear, MapTrifold, Plus, Printer, Rows, Truck } from "@phosphor-icons/react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { useImagemProtegida } from "../../lib/imagem";

import { imprimirDocumento } from "../../lib/documentos";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { avisoPopupBloqueado, brl, horaBR } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { AvisoWarn, Drawer, Empty, ListaTruncada, Modal, Spinner, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroCarregar, ErroOpcoes, erroDoDetalhe } from "../../ui/ErroCarregar";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { CelulaAbrir } from "../../ui/LinkLinha";
import { MdfeDaCarga } from "../fiscal/Mdfe";
import { useVisaoEntregas } from "./quadro-visao";
import { chegadaTexto, duracao, ErroMapaEntregas, useMapaEntregas } from "./rotaEntrega";
import "./entregas.css";
import { FUSO_BRASILIA, dataCurta, fmtDataHoraSeg, hojeISO } from "../../lib/datas";
import { somaDias } from "./comum";
import { numeroAte } from "../../lib/numeros";
import { ativosOuAtual, useFuncionarios } from "../../lib/listas-apoio";

const EntregasQuadro = lazy(() => import("./EntregasQuadro"));
const MontarCargasDia = lazy(() => import("./MontarCargasDia"));
const RotaCargaMapa = lazy(() => import("./RotaCargaMapa"));

type Carga = Schemas["CargaEntrega"];
type Parada = Schemas["ParadaEntrega"];

const hora = (iso?: string | null) => horaBR(iso, { tz: FUSO_BRASILIA, vazio: "" });
const STATUS_CARGA: Record<string, [string, string]> = { separando: ["Separando", "s-wait"], pronta: ["Pronta", "s-info"], em_rota: ["Em rota", "s-info"], concluida: ["Concluída", "s-ok"], cancelada: ["Cancelada", "s-cancel"] };
const PARADA: Record<string, [string, string]> = { pendente: ["A entregar", "s-draft"], chegou: ["No local", "s-info"], entregue: ["Entregue", "s-ok"], nao_entregue: ["Não entregue", "s-wait"], adiada: ["Adiada", "s-wait"] };
// DUP-245: as chaves são as de `FORMAS_RECEBIMENTO` (`lib/offline/entregas-regras.ts`); o rótulo daqui é o de texto corrido, que NÃO sai do `toLowerCase()` do botão
// («Pix» fica «Pix», «Não recebi» vira «não recebeu»): por isso o mapa fica.
const FORMA: Record<string, string> = { dinheiro: "dinheiro", pix: "Pix", cartao: "cartão", nao_recebi: "não recebeu" };

/** Vendas › Entregas (LX-07): as cargas do dia, o andamento de cada parada, as provas e o que voltou. */
export function EntregasGestor() {
  const can = useCan();
  const qc = useQueryClient();
  const [dia, setDia] = useState(hojeISO());
  const [aberta, setAberta] = useState<string | null>(null);
  const [nova, setNova] = useState(false);
  const [montarDia, setMontarDia] = useState(false);
  const [config, setConfig] = useState(false);
  const [visao, setVisao] = useVisaoEntregas();
  const lista = useQuery({
    queryKey: ["/entregas", dia],
    queryFn: () => api.call(api.client.GET("/entregas", { params: { query: { dia: dia || undefined, per_page: 100 } } })),
    placeholderData: keepPreviousData,
    refetchInterval: 30_000,
  });
  const r = lista.data?.resumo;
  const cargas = lista.data?.items ?? [];
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>Entregas</h1>
        </div>
        <div className="actions">
          <label className="ent-dia"><CalendarBlank className="ic" aria-hidden /><input type="date" value={dia} onChange={(e) => setDia(e.target.value)} aria-label="Dia das entregas" data-testid="entregas-dia" /></label>
          <Link to="/vendas/entregas/acompanhamento" className="btn" data-testid="entregas-acompanhar"><Truck className="ic" />Acompanhar o dia</Link>
          {can("vendas.auxiliares.editar") && <button className="btn" onClick={() => setConfig(true)} data-testid="entregas-configurar"><Gear className="ic" />Configurar</button>}
          {can("vendas.entregas.criar") && <button className="btn" onClick={() => setMontarDia(true)} data-testid="entregas-montar-dia"><Truck className="ic" />Montar cargas do dia</button>}
          {can("vendas.entregas.criar") && <button className="btn primary" onClick={() => setNova(true)} data-testid="entregas-nova-carga"><Plus className="ic" />Nova carga</button>}
        </div>
      </div>
      <div className="stats reveal" data-testid="entregas-resumo">
        {[
          ["Cargas na rua", String(r?.cargas_na_rua ?? 0)],
          ["Paradas feitas", `${r?.paradas_feitas ?? 0} de ${r?.paradas_total ?? 0}`],
          ["Recebido na rua", brl(r?.recebido ?? 0)],
          ["Voltaram", String(r?.voltaram ?? 0)],
        ].map(([l, v]) => (
          <div className="stat" key={l}><div className="l">{l}</div><div className="v num">{v}</div></div>
        ))}
      </div>
      <div className="toolbar reveal">
        <div className="seg visao" role="group" aria-label="Visão">
          <button aria-label="Lista" aria-pressed={visao === "lista"} onClick={() => setVisao("lista")} data-testid="visao-lista">
            <Rows className="ic" />
            <span className="lb2">Lista</span>
          </button>
          <button aria-label="Quadro" aria-pressed={visao === "quadro"} onClick={() => setVisao("quadro")} data-testid="visao-quadro">
            <Columns className="ic" />
            <span className="lb2">Quadro</span>
          </button>
        </div>
      </div>
      {lista.isLoading ? <Spinner /> : lista.isError ? <Empty title="Não foi possível carregar as entregas" text="Tente de novo em instantes." /> : cargas.length === 0 ? (
        <Empty icon={<Truck />} title="Nenhuma carga neste dia" text={can("vendas.entregas.criar") ? "Monte uma carga com as vendas faturadas que ainda não foram entregues." : "As cargas montadas aparecem aqui."} />
      ) : visao === "quadro" ? (
        <Suspense fallback={<Spinner />}>
          <EntregasQuadro cargas={cargas} aoAbrirCarga={setAberta} />
        </Suspense>
      ) : (
        <div className="table-wrap reveal">
          <table aria-label="Entregas" className="ent-tab" data-testid="entregas-lista">
            <thead><tr><th>Carga</th><th>Entregador</th><th>Situação</th><th>Paradas</th><th className="r">A receber</th><th className="r">Recebido</th><th>Saída</th></tr></thead>
            <tbody>
              {cargas.map((c) => {
                const [t, cls] = STATUS_CARGA[c.status]!;
                return (
                  <tr key={c.id} className="clicavel" {...linhaClicavel(() => setAberta(c.id))} data-testid="entrega-linha">
                    <td data-l="Carga"><CelulaAbrir aoAbrir={() => setAberta(c.id)}><b>nº {c.numero}</b></CelulaAbrir></td>
                    <td data-l="Entregador">{c.entregador_nome}</td>
                    <td data-l="Situação"><span className={`status ${cls}`}>{t}</span></td>
                    <td data-l="Paradas" className="num">{c.entregues + c.nao_entregues} de {c.paradas}{c.nao_entregues ? ` · ${c.nao_entregues} voltou` : ""}</td>
                    <td data-l="A receber" className="r num">{Number(c.a_receber) > 0 ? brl(c.a_receber) : "—"}</td>
                    <td data-l="Recebido" className="r num">{Number(c.recebido) > 0 ? brl(c.recebido) : "—"}</td>
                    <td data-l="Saída">{hora(c.saiu_em) || "—"}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      <CargaDrawer id={aberta} onFechar={() => setAberta(null)} />
      {nova && <NovaCargaGestor onFechar={() => setNova(false)} onCriada={(id) => { setNova(false); void qc.invalidateQueries({ queryKey: ["/entregas"] }); setAberta(id); }} />}
      {montarDia && (
        <Suspense fallback={null}>
          <MontarCargasDia onFechar={() => setMontarDia(false)} onCriadas={() => { setMontarDia(false); void qc.invalidateQueries({ queryKey: ["/entregas"] }); }} />
        </Suspense>
      )}
      {config && <Configurar onFechar={() => setConfig(false)} />}
    </>
  );
}

// ---------- A carga ----------

function CargaDrawer({ id, onFechar }: { id: string | null; onFechar: () => void }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [prova, setProva] = useState<Parada | null>(null);
  const q = useQuery({
    queryKey: ["/entregas", id],
    enabled: !!id,
    queryFn: () => api.call(api.client.GET("/entregas/{id}", { params: { path: { id: id! } } })),
    refetchInterval: 20_000,
  });
  const c = q.data;
  const refrescar = (nova: Carga) => {
    qc.setQueryData(["/entregas", id], nova);
    void qc.invalidateQueries({ queryKey: ["/entregas"], exact: false });
  };
  const executar = useMutation({
    mutationFn: (f: () => Promise<Carga>) => f(),
    onSuccess: refrescar,
    onError: (e: Error) => toast(e.message || "Não foi possível concluir.", "erro"),
  });
  const mover = (p: Parada, d: -1 | 1) => {
    if (!c) return;
    const ids = c.paradas.map((x) => x.id);
    const i = ids.indexOf(p.id);
    const j = i + d;
    if (j < 0 || j >= ids.length) return;
    [ids[i], ids[j]] = [ids[j]!, ids[i]!];
    executar.mutate(() => api.call(api.client.PUT("/entregas/{id}/rota", { params: { path: { id: c.id } }, body: { paradas: ids } })));
  };
  const desfazer = async (p: Parada) => {
    if (!c) return;
    if (!(await confirm("Desfazer esta entrega?", `Estorna o recebimento de ${brl(p.valor_recebido)}, se houve, e devolve a venda à situação anterior. A parada volta para a rota.`, "Desfazer", true))) return;
    executar.mutate(() => api.call(api.client.POST("/entregas/{id}/paradas/{parada_id}/desfazer", { params: { path: { id: c.id, parada_id: p.id } } })));
  };
  const cancelar = async () => {
    if (!c || !(await confirm("Cancelar a carga?", "As vendas voltam a poder entrar em outra carga.", "Cancelar carga", true))) return;
    executar.mutate(() => api.call(api.client.POST("/entregas/{id}/cancelar", { params: { path: { id: c.id } } })));
  };
  const aberta = c && c.status !== "concluida" && c.status !== "cancelada";
  const otimizar = useMutation({
    mutationFn: (cid: string) => api.call(api.client.POST("/entregas/{id}/otimizar", { params: { path: { id: cid } } })),
    onSuccess: (nova) => {
      refrescar(nova);
      toast(nova.rota?.km != null ? `Rota otimizada: ${numeroAte(nova.rota.km, 3)} km` : "Rota otimizada");
    },
    onError: (e: Error) => toast(e.message || "Não foi possível otimizar a rota.", "erro"),
  });
  // erro-silencioso: a falha do mapa já aparece na carga, em <ErroMapaEntregas mapa={mapa} /> (a mesma faixa do Modo entregador)
  const mapa = useMapaEntregas(!!c?.rota);
  const emAberto = c ? c.paradas.filter((p) => p.status !== "entregue" && p.status !== "nao_entregue").length : 0;
  const podeRota = can("vendas.entregas.criar|vendas.entregas.editar");
  return (
    <Drawer open={!!id} onClose={onFechar} label="Carga de entrega">
      <div className="ent-drawer" data-testid="entrega-detalhe">
        {erroDoDetalhe(q) ? <ErroCarregar q={q} oque="a carga" /> : !c ? <div className="cp-centro"><Spinner /></div> : (
          <>
            <header className="ent-dr-cab">
              <div><div className="eyebrow">Carga nº {c.numero}</div><h2>{c.entregador_nome}</h2></div>
              <span className={`status ${STATUS_CARGA[c.status]![1]}`}>{STATUS_CARGA[c.status]![0]}</span>
              <button className="btn ghost" onClick={onFechar} aria-label="Fechar">Fechar</button>
            </header>
            <p className="ent-dr-res">{c.entregues} entregues · {c.nao_entregues} voltaram · a receber <b className="num">{brl(c.a_receber)}</b> · recebido <b className="num">{brl(c.recebido)}</b></p>
            {c.paradas.some((p) => p.pendencia) && <AvisoWarn className="ent-aviso-topo">{c.paradas.filter((p) => p.pendencia).length} {c.paradas.filter((p) => p.pendencia).length === 1 ? "parada com pendência" : "paradas com pendência"}: confira abaixo.</AvisoWarn>}
            <MdfeDaCarga cargaId={c.id} status={c.status} />
            {aberta && podeRota && emAberto > 0 && (
              <div className="ent-rota-barra">
                <button className="btn" onClick={() => otimizar.mutate(c.id)} disabled={otimizar.isPending} data-testid="entrega-otimizar">
                  <MapTrifold className="ic" />{otimizar.isPending ? "Calculando a rota…" : c.rota ? "Reotimizar a rota" : "Otimizar a rota"}
                </button>
                <small className="ent-sub">Parte da loja e escolhe a melhor ordem pelas ruas. Você ainda pode mudar a ordem à mão.</small>
              </div>
            )}
            {c.status !== "cancelada" && c.paradas.some((p) => p.itens.length > 0) && (
              <div className="ent-rota-barra">
                <button className="btn" onClick={() => imprimirDocumento(`/imprimir/separacao?id=${c.id}&formato=a4`, undefined, avisoPopupBloqueado(toast))} data-testid="entrega-lista-separacao"><Printer className="ic" />Lista de separação</button>
                <button className="btn" onClick={() => imprimirDocumento(`/imprimir/separacao?id=${c.id}&formato=termico`, undefined, avisoPopupBloqueado(toast))} data-testid="entrega-lista-termica">Térmica 80 mm</button>
                <small className="ent-sub">Itens de todas as vendas somados por produto e as paradas da última para a primeira (a última entra primeiro no carro).</small>
              </div>
            )}
            {c.rota && (
              <div className="ent-rota-res" data-testid="entrega-rota-resumo">
                {c.rota.km != null ? (
                  <p><b className="num">{numeroAte(c.rota.km, 3)} km</b> · <b className="num">{duracao(c.rota.minutos ?? 0)}</b> de direção · {c.rota.provedor !== "proximidade" ? "pelas ruas" : "estimativa em linha reta"}{c.rota.origem_lat == null ? " · a loja não tem endereço no cadastro: a rota parte da primeira parada" : ""}</p>
                ) : (
                  <p>A ordem mudou à mão. Reotimize para ver km e horários de chegada.</p>
                )}
                {c.rota.sem_ponto > 0 && <AvisoWarn>{c.rota.sem_ponto} {c.rota.sem_ponto === 1 ? "parada não foi achada" : "paradas não foram achadas"} no mapa (sem endereço ou endereço desconhecido). {c.rota.sem_ponto === 1 ? "Ficou" : "Ficaram"} no fim da rota.</AvisoWarn>}
              </div>
            )}
            {c.rota && <ErroMapaEntregas mapa={mapa} />}
            {c.rota && mapa.data && (
              <Suspense fallback={<Spinner />}>
                <RotaCargaMapa carga={c} tilesUrl={mapa.data.tiles_url} pmtilesUrl={mapa.data.pmtiles_url} atribuicao={mapa.data.atribuicao} />
              </Suspense>
            )}
            <ol className="ent-dr-par">
              {c.paradas.map((p, n) => {
                const [t, cls] = PARADA[p.status]!;
                return (
                  <li key={p.id} data-testid="entrega-parada" data-status={p.status}>
                    <div className="ent-dr-t">
                      <b>{n + 1}. {p.cliente_nome}</b>
                      <span className={`status ${cls}`}>{t}{p.status === "entregue" ? ` ${hora(p.concluida_em)}` : ""}</span>
                    </div>
                    <small>venda nº {p.numero_venda} · {p.endereco || "sem endereço"}</small>
                    {p.eta_min != null && p.status !== "entregue" && p.status !== "nao_entregue" && <small className="ent-eta" data-testid="entrega-eta">{chegadaTexto(c.saiu_em, p.eta_min)}{p.trecho_km != null && p.trecho_km > 0 ? ` · ${numeroAte(p.trecho_km, 3)} km do ponto anterior` : ""}</small>}
                    <small>
                      {Number(p.a_receber) > 0 ? `receber ${brl(p.a_receber)}` : "sem valor a receber"}
                      {p.status === "entregue" && p.forma_recebimento ? ` · ${FORMA[p.forma_recebimento]} ${brl(p.valor_recebido)}` : ""}
                      {p.status === "nao_entregue" || p.status === "adiada" ? ` · ${p.motivo}` : ""}
                    </small>
                    {p.pendencia && <AvisoWarn role="alert" data-testid="entrega-pendencia">{p.pendencia}{Number(p.valor_recebido) > 0 && p.forma_recebimento && p.forma_recebimento !== "nao_recebi" ? ` Valor recebido na porta: ${brl(p.valor_recebido)} (${FORMA[p.forma_recebimento]}).` : ""}</AvisoWarn>}
                    <div className="ent-dr-ac">
                      {(p.tem_foto || p.tem_assinatura) && <button className="btn sm" onClick={() => setProva(p)} data-testid="entrega-ver-prova">Ver a prova</button>}
                      {p.status === "entregue" && !p.situacao_ok && can("vendas.entregas.editar") && (
                        <button className="btn sm" onClick={() => executar.mutate(() => api.call(api.client.POST("/entregas/{id}/paradas/{parada_id}/reprocessar", { params: { path: { id: c.id, parada_id: p.id } } })))}>Acertar a situação</button>
                      )}
                      {(p.status === "entregue" || p.status === "nao_entregue") && can("vendas.entregas.excluir") && <button className="btn sm" onClick={() => void desfazer(p)} data-testid="entrega-desfazer">Desfazer</button>}
                      {aberta && p.status !== "entregue" && p.status !== "nao_entregue" && can("vendas.entregas.criar|vendas.entregas.editar") && (
                        <>
                          <button className="btn sm icon" aria-label="Subir na rota" disabled={n === 0} onClick={() => mover(p, -1)}><ArrowUp className="ic" /></button>
                          <button className="btn sm icon" aria-label="Descer na rota" disabled={n === c.paradas.length - 1} onClick={() => mover(p, 1)}><ArrowDown className="ic" /></button>
                        </>
                      )}
                      {p.navegar_url && <a className="btn sm" href={p.navegar_url} target="_blank" rel="noreferrer">Mapa</a>}
                    </div>
                  </li>
                );
              })}
            </ol>
            {aberta && can("vendas.entregas.excluir") && c.entregues === 0 && <button className="btn" onClick={() => void cancelar()} data-testid="entrega-cancelar">Cancelar a carga</button>}
          </>
        )}
      </div>
      {prova && c && <ProvaModal carga={c} parada={prova} onFechar={() => setProva(null)} />}
      {node}
    </Drawer>
  );
}

function ProvaModal({ carga, parada, onFechar }: { carga: Carga; parada: Parada; onFechar: () => void }) {
  const base = `/v1/entregas/${carga.id}/paradas/${parada.id}`;
  const foto = useImagemProtegida(parada.tem_foto ? `${base}/foto` : null).url;
  const ass = useImagemProtegida(parada.tem_assinatura ? `${base}/assinatura` : null).url;
  return (
    <Modal open onClose={onFechar} title={`Prova · ${parada.cliente_nome}`}>
      <div className="ent-prova-g" data-testid="entrega-prova">
        <p className="ent-sub">{parada.concluida_em ? fmtDataHoraSeg(parada.concluida_em, FUSO_BRASILIA) : ""}{parada.distancia_m != null ? ` · a ${Math.round(parada.distancia_m)} m da porta` : parada.lat != null ? " · com a localização do aparelho" : " · sem localização"}</p>
        <p>Recebeu: <b>{parada.recebeu_nome || "—"}</b>{parada.forma_recebimento ? ` · pagamento: ${FORMA[parada.forma_recebimento]}, ${brl(parada.valor_recebido)}` : ""}</p>
        {parada.tem_foto && (foto ? <img src={foto} alt="Foto da entrega" className="ent-prova-img" /> : <Spinner />)}
        {parada.tem_assinatura && (ass ? <img src={ass} alt="Assinatura de quem recebeu" className="ent-prova-ass" /> : <Spinner />)}
      </div>
    </Modal>
  );
}

// ---------- Nova carga (gestor) ----------

type Venda = Schemas["VendaElegivelEntrega"];
type Vista = "hoje" | "proximas" | "sem" | "todas" | "intervalo";
type OrdemVendas = "bairro" | "cidade" | "prazo" | "numero";

/** ENT-01: os pedidos do dia. Mostra as vendas faturadas por prazo de entrega (padrão: hoje e atrasadas), agrupa por bairro ou cidade e monta a carga da seleção. */
function NovaCargaGestor({ onFechar, onCriada }: { onFechar: () => void; onCriada: (id: string) => void }) {
  const toast = useToast();
  const [escolhidas, setEscolhidas] = useState<Record<string, Venda>>({});
  const [receber, setReceber] = useState<Record<string, boolean>>({});
  const [entregador, setEntregador] = useState("");
  const [obs, setObs] = useState("");
  const [salvando, setSalvando] = useState(false);
  const enviar = useIntencao(); // ROB-48: o segundo toque em «Montar carga» reusa a chave e não monta outra carga
  const [vista, setVista] = useState<Vista>("hoje");
  const [de, setDe] = useState("");
  const [ate, setAte] = useState("");
  const [ordem, setOrdem] = useState<OrdemVendas>("bairro");
  const dia = hojeISO();
  const filtro = {
    hoje_atrasados: vista === "hoje" || undefined,
    prazo_de: vista === "proximas" ? somaDias(dia, 1) : vista === "intervalo" && de ? de : undefined,
    prazo_ate: vista === "intervalo" && ate ? ate : undefined,
    sem_prazo: vista === "sem" || undefined,
    ordem,
  };
  const lista = useQuery({
    queryKey: ["/entregas/elegiveis", filtro],
    queryFn: () => api.call(api.client.GET("/entregas/elegiveis", { params: { query: { ...filtro, per_page: 200 } } })),
    placeholderData: keepPreviousData,
  });
  const funcs = useFuncionarios();
  const cfg = useQuery({ queryKey: ["/entregas/config"], queryFn: () => api.call(api.client.GET("/entregas/config")) });
  const com = new Set((cfg.data?.entregadores ?? []).map((x) => x.funcionario_id));
  const itens = lista.data?.items ?? [];
  const prazos = lista.data?.prazos;
  const marcadas = Object.values(escolhidas);
  const alternar = (v: Venda, on: boolean) =>
    setEscolhidas((a) => {
      const n = { ...a };
      if (on) n[v.pedido_id] = v;
      else delete n[v.pedido_id];
      return n;
    });
  const alternarGrupo = (vs: Venda[], on: boolean) =>
    setEscolhidas((a) => {
      const n = { ...a };
      for (const v of vs) {
        if (on) n[v.pedido_id] = v;
        else delete n[v.pedido_id];
      }
      return n;
    });
  // grupos na ordem em que a lista veio (o servidor já ordena por bairro ou cidade)
  const grupos: { chave: string; titulo: string; vendas: Venda[] }[] = [];
  for (const v of itens) {
    const chave = ordem === "cidade" ? v.cidade : ordem === "bairro" ? v.bairro : "";
    const titulo = ordem === "cidade" ? [v.cidade || "Sem cidade", v.bairro].filter(Boolean).join(" · ") : ordem === "bairro" ? v.bairro || "Sem bairro" : "";
    const chaveG = ordem === "cidade" ? `${v.cidade}|${v.bairro}` : chave;
    const ult = grupos[grupos.length - 1];
    if (ult && ult.chave === chaveG) ult.vendas.push(v);
    else grupos.push({ chave: chaveG, titulo, vendas: [v] });
  }
  const criar = async () => {
    setSalvando(true);
    try {
      const body = { entregador_id: entregador, observacao: obs || undefined, paradas: marcadas.map((v) => ({ pedido_id: v.pedido_id, receber: receber[v.pedido_id] ?? Number(v.a_receber_sugerido) > 0 })) };
      const c = await enviar(body, (chave) => api.call(api.client.POST("/entregas", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      toast(`Carga nº ${c.numero} montada`);
      onCriada(c.id);
    } catch (e) {
      toast((e as Error).message || "Não foi possível montar a carga.", "erro");
    } finally {
      setSalvando(false);
    }
  };
  const chips: [Vista, string, number | undefined][] = [
    ["hoje", "Hoje e atrasadas", prazos ? prazos.hoje + prazos.atrasadas : undefined],
    ["proximas", "Próximos dias", prazos?.futuras],
    ["sem", "Sem data", prazos?.sem_prazo],
    ["todas", "Todas", prazos ? prazos.hoje + prazos.atrasadas + prazos.futuras + prazos.sem_prazo : undefined],
  ];
  return (
    <Modal
      open
      onClose={onFechar}
      wide
      title="Nova carga de entrega"
      footer={<><button className="btn" onClick={onFechar}>Cancelar</button><button className="btn primary" disabled={!marcadas.length || !entregador || salvando} onClick={() => void criar()} data-testid="entregas-montar">Montar a carga{marcadas.length ? ` (${marcadas.length})` : ""}</button></>}
    >
      <div className="ent-nova">
        <label className="ent-campo">Entregador
          <select value={entregador} onChange={(e) => setEntregador(e.target.value)} data-testid="entregas-entregador">
            <option value="">Escolha…</option>
            {ativosOuAtual(funcs.data?.items, entregador).map((f) => <option key={f.id} value={f.id}>{f.nome}{com.has(f.id) ? "" : " (sem caixa)"}</option>)}
          </select>
        </label>
        <ErroOpcoes q={funcs} oque="os entregadores" />
        <ErroOpcoes q={cfg} oque="os caixas dos entregadores" />
        <label className="ent-campo">Observação (opcional)<input value={obs} onChange={(e) => setObs(e.target.value)} maxLength={500} /></label>
        <div className="ent-filtros" data-testid="entregas-filtros">
          <div className="ent-chips" role="group" aria-label="Prazo de entrega">
            {chips.map(([k, l, n]) => (
              <button key={k} type="button" className="ent-chip" aria-pressed={vista === k} onClick={() => setVista(k)} data-testid={`entregas-prazo-${k}`}>{l}{n != null ? <span className="num"> {n}</span> : null}</button>
            ))}
            <button type="button" className="ent-chip" aria-pressed={vista === "intervalo"} onClick={() => setVista("intervalo")} data-testid="entregas-prazo-intervalo"><CalendarBlank className="ic" aria-hidden />Datas</button>
          </div>
          {vista === "intervalo" && (
            <div className="ent-datas">
              <label className="ent-campo">De<input type="date" value={de} max={ate || undefined} onChange={(e) => setDe(e.target.value)} data-testid="entregas-prazo-de" /></label>
              <label className="ent-campo">Até<input type="date" value={ate} min={de || undefined} onChange={(e) => setAte(e.target.value)} data-testid="entregas-prazo-ate" /></label>
            </div>
          )}
          <label className="ent-campo ent-ordem">Agrupar por
            <select value={ordem} onChange={(e) => setOrdem(e.target.value as OrdemVendas)} data-testid="entregas-ordem">
              <option value="bairro">Bairro</option>
              <option value="cidade">Cidade</option>
              <option value="prazo">Prazo</option>
              <option value="numero">Número da venda</option>
            </select>
          </label>
        </div>
        <CorpoDaLista
          q={lista}
          oque="as vendas para entregar"
          vazio={itens.length === 0 ? (
            <Empty
              title={vista === "hoje" ? "Nenhuma venda com entrega para hoje" : "Nenhuma venda para entregar"}
              text={vista === "hoje" && prazos && prazos.futuras + prazos.sem_prazo > 0 ? `Há ${prazos.futuras} para os próximos dias e ${prazos.sem_prazo} sem data. Troque o filtro acima para vê-las.` : "As vendas faturadas que ainda não foram entregues aparecem aqui."}
            />
          ) : null}
        >
          <>
            <div className="ent-sel-barra">
              <button type="button" className="btn sm" onClick={() => alternarGrupo(itens, true)} data-testid="entregas-selecionar-todas">Escolher as {itens.length} listadas</button>
              {marcadas.length > 0 && <button type="button" className="btn sm ghost" onClick={() => setEscolhidas({})}>Limpar ({marcadas.length})</button>}
              <small className="ent-sub">Depois de montar, use «Otimizar a rota» na carga para ordenar as paradas.</small>
            </div>
            {/* ROB-30: a API devolve até 200; as vendas além delas não entram no mapa nem na escolha. */}
            {(lista.data?.total ?? 0) > itens.length && <ListaTruncada teto={itens.length} total={lista.data?.total} dica="refine pelo prazo" />}
            <div className="table-wrap">
              <table aria-label="Vendas para entregar" className="ent-tab">
                <thead><tr><ThAcoes rotulo="Selecionar" /><th>Venda</th><th>Cliente</th><th>Prazo</th><th>Pagamento</th><th className="r">Total</th><th>Receber na porta</th></tr></thead>
                {grupos.map((g) => {
                  const todas = g.vendas.every((v) => escolhidas[v.pedido_id]);
                  const algumas = g.vendas.some((v) => escolhidas[v.pedido_id]);
                  return (
                    <tbody key={g.chave || "todas"} data-testid="entregas-grupo">
                      {g.titulo && (
                        <tr className="ent-grupo">
                          <td colSpan={7}>
                            <label>
                              <input type="checkbox" checked={todas} ref={(el) => { if (el) el.indeterminate = algumas && !todas; }} onChange={(e) => alternarGrupo(g.vendas, e.target.checked)} aria-label={`Escolher todas as vendas de ${g.titulo}`} data-testid="entregas-grupo-todas" />
                              <b>{g.titulo}</b> <span className="ent-sub">{g.vendas.length} {g.vendas.length === 1 ? "venda" : "vendas"}</span>
                            </label>
                          </td>
                        </tr>
                      )}
                      {g.vendas.map((v) => (
                        <tr key={v.pedido_id}>
                          <td><input type="checkbox" checked={!!escolhidas[v.pedido_id]} onChange={(e) => alternar(v, e.target.checked)} aria-label={`Escolher a venda ${v.numero_venda}`} data-testid="entregas-venda" /></td>
                          <td data-l="Venda">nº {v.numero_venda}</td>
                          <td data-l="Cliente">{v.cliente_nome}<small className="ent-sub"> {[v.bairro, v.cidade].filter(Boolean).join(" · ")}</small></td>
                          <td data-l="Prazo">{v.prazo_entrega ? <>{dataCurta(v.prazo_entrega)}{v.atrasada && <span className="status s-wait ent-atraso"> atrasada</span>}</> : <span className="ent-sub">sem data</span>}</td>
                          <td data-l="Pagamento">{v.pagamento || "—"}</td>
                          <td data-l="Total" className="r num">{brl(v.total)}</td>
                          <td data-l="Receber na porta">
                            {Number(v.a_receber_sugerido) > 0 || v.pagamento ? (
                              <label><input type="checkbox" checked={receber[v.pedido_id] ?? Number(v.a_receber_sugerido) > 0} disabled={!v.pagamento} onChange={(e) => setReceber({ ...receber, [v.pedido_id]: e.target.checked })} /> Receber</label>
                            ) : "—"}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  );
                })}
              </table>
            </div>
          </>
        </CorpoDaLista>
      </div>
    </Modal>
  );
}

// ---------- Configurar ----------

function Configurar({ onFechar }: { onFechar: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const cfg = useQuery({ queryKey: ["/entregas/config"], queryFn: () => api.call(api.client.GET("/entregas/config")) });
  const sits = useQuery({ queryKey: ["/situacoes-pedido"], queryFn: () => api.call(api.client.GET("/situacoes-pedido")) });
  const funcs = useFuncionarios();
  const contas = useQuery({ queryKey: ["/financeiro/contas-bancarias"], queryFn: () => api.call(api.client.GET("/financeiro/contas-bancarias")) });
  const [situacao, setSituacao] = useState<string | null>(null);
  const [caixas, setCaixas] = useState<Record<string, string> | null>(null);
  const atualSit = situacao ?? cfg.data?.situacao_entregue_id ?? "";
  const atualCaixas = caixas ?? Object.fromEntries((cfg.data?.entregadores ?? []).map((x) => [x.funcionario_id, x.conta_id]));
  const salvar = useMutation({
    mutationFn: () =>
      api.call(api.client.PUT("/entregas/config", { body: { situacao_entregue_id: atualSit || undefined, entregadores: Object.entries(atualCaixas).filter(([, c]) => c).map(([funcionario_id, conta_id]) => ({ funcionario_id, conta_id })) } })),
    onSuccess: () => {
      toast("Configuração das entregas salva");
      void qc.invalidateQueries({ queryKey: ["/entregas/config"] });
      onFechar();
    },
    onError: (e: Error) => toast(e.message || "Não foi possível salvar.", "erro"),
  });
  const contasLista = (contas.data as { items?: Array<{ id: string; nome: string }> } | undefined)?.items ?? [];
  return (
    <Modal open onClose={onFechar} title="Configurar as entregas" footer={<><button className="btn" onClick={onFechar}>Cancelar</button><button className="btn primary" onClick={() => salvar.mutate()} disabled={salvar.isPending || cfg.isLoading || erroDoDetalhe(cfg)} data-testid="entregas-config-salvar">Salvar</button></>}>
      {erroDoDetalhe(cfg) ? <ErroCarregar q={cfg} oque="a configuração das entregas" /> : <div className="ent-nova">
        <label className="ent-campo">Situação da venda ao ser entregue
          <select value={atualSit} onChange={(e) => setSituacao(e.target.value)} data-testid="entregas-config-situacao">
            <option value="">Não mudar a situação</option>
            {(sits.data ?? []).filter((s) => s.etapa === "venda").map((s) => <option key={s.id} value={s.id}>{s.nome}</option>)}
          </select>
          <small className="ent-sub">As automações da situação (estoque, financeiro, nota, mensagem) rodam como em qualquer troca.</small>
        </label>
        <ErroOpcoes q={sits} oque="as situações" />
        <div>
          <p className="ent-rot">Caixa de cada entregador</p>
          <p className="ent-sub">A conta que recebe o dinheiro e o Pix da porta. Sem caixa, a carga não pode cobrar na entrega.</p>
          <ErroOpcoes q={funcs} oque="os entregadores" />
          <ErroOpcoes q={contas} oque="as contas bancárias" />
          {ativosOuAtual(funcs.data?.items, (cfg.data?.entregadores ?? []).map((x) => x.funcionario_id)).map((f) => (
            <label key={f.id} className="ent-campo ent-caixa">{f.nome}
              <select value={atualCaixas[f.id] ?? ""} onChange={(e) => setCaixas({ ...atualCaixas, [f.id]: e.target.value })} data-testid="entregas-config-caixa">
                <option value="">Sem caixa</option>
                {contasLista.map((c) => <option key={c.id} value={c.id}>{c.nome}</option>)}
              </select>
            </label>
          ))}
        </div>
      </div>}
    </Modal>
  );
}
