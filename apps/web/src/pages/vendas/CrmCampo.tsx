import type { Schemas } from "@nitrous/api-client";
import { ArrowLeft, ArrowRight, Check, MapTrifold, Plus, Path as RouteIcon, Sparkle, UserFocus, Warning } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Suspense, lazy, useEffect, useMemo, useState } from "react";
import { api, useCan } from "../../lib/session";
import { AdicionarVisitaSheet } from "../campo/AdicionarVisita";
import { Cliente360Sheet } from "../campo/Cliente360";
import { ListaOrdenavel } from "../campo/ListaOrdenavel";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Mapa, type PinoMapa } from "../../ui/Mapa";
import { Paginacao } from "../../ui/Paginacao";
import { Button, Empty, Field, Input, Select, Spinner, Tabs, ThAcoes, useToast } from "../../ui/ui";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { VendasTabs } from "./comum";
import { CadenciasTab } from "./CrmCampoCadencias";
import { ExecucaoTab } from "./CrmCampoExec";
import { MetasTab } from "./CrmCampoMetas";
import { OportunidadesTab } from "./CrmCampoOport";
import { PainelTab } from "./CrmCampoPainel";
import { msgErroSimples } from "../../lib/erro";
import { capitalizar, dataCurta, fmtDiaISO, fmtDiaSemanaMes, fmtHora, hojeISO, intervaloDaSemana, NOMES_DIA_SEMANA, NOMES_DIA_SEMANA_CURTO, somaDias } from "../../lib/datas";
import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { digits } from "../../lib/format";
import { numeroAte } from "../../lib/numeros";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import "../campo/crm-campo.css";
import "./crm-campo-gestor.css";
import { ComMicrofone } from "../../ui/Microfone";
import { SelectBusca } from "../../ui/SelectBusca";

const MapaCarteiraTab = lazy(() => import("./CrmCampoMapa"));

type Dia = Schemas["DiaRoteiro"];
type ParadaR = Schemas["ParadaRoteiro"];
type Vendedor = Schemas["PositivacaoVendedor"];

const maisDias = (s: string, n: number) => somaDias(s, n);
const segundaDe = (s: string) => intervaloDaSemana(1, s).de;
const rotuloSemana = (de: string, ate: string) => `${dataCurta(de)} a ${dataCurta(ate)}`;
const diaSem = (s: string) => NOMES_DIA_SEMANA_CURTO[new Date(`${s}T12:00:00`).getDay()]!;
const diaLongo = (s: string) => fmtDiaSemanaMes(`${s}T12:00:00`, "long");
const FREQ = [{ value: "semanal", label: "Semanal" }, { value: "quinzenal", label: "Quinzenal" }, { value: "mensal", label: "Mensal" }];
const cap = (s: string) => (s ? s[0]!.toUpperCase() + s.slice(1) : "");

const useConfig = () => useQuery({ queryKey: ["rotas-visita", "config"], queryFn: () => api.call(api.client.GET("/rotas-visita/config")), staleTime: 60_000 });

// ---------- Roteiro ----------

function RoteiroTab() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const vends = useFuncionariosOpcoes();
  const cfg = useConfig();
  const [vend, setVend] = useState("");
  const [semana, setSemana] = useState(segundaDe(hojeISO()));
  const [diaSel, setDiaSel] = useState(hojeISO());
  const [ver, setVer] = useState<{ id: string; nome: string } | null>(null);
  const [adicionar, setAdicionar] = useState<string | null>(null);
  useEffect(() => { if (!vend && vends.data?.length) setVend(vends.data[0]!.value); }, [vend, vends.data]);
  const chave = ["crm", "roteiro", vend, semana];
  const rot = useQuery({ queryKey: chave, enabled: !!vend, queryFn: () => api.call(api.client.GET("/crm-campo/roteiro", { params: { query: { vendedor_id: vend, semana } } })) });
  const dias = useMemo(() => rot.data?.dias ?? [], [rot.data]);
  // O dia escolhido só vira o primeiro da semana na tela (derivado, sem gravar): sábado e domingo só aparecem quando há rota. Gravar a troca
  // no estado fazia o vendedor com rota no sábado abrir na segunda, porque o gestor antes via a semana de outro vendedor sem rota no fim de semana.
  const diaAtivo = dias.some((d) => d.data === diaSel) ? diaSel : (dias.find((d) => d.data === hojeISO())?.data ?? dias[0]?.data ?? diaSel);
  const dia: Dia | undefined = dias.find((d) => d.data === diaAtivo);
  const atualizar = () => void qc.invalidateQueries({ queryKey: ["crm"] });
  const gerar = useMutation({
    mutationFn: () => api.call(api.client.POST("/crm-campo/roteiro/gerar", { body: { vendedor_id: vend, semana } })),
    onSuccess: (r) => { toast(r.incluidas + r.roladas === 0 ? "O roteiro já está atualizado" : `${r.incluidas} ${r.incluidas === 1 ? "visita incluída" : "visitas incluídas"} · ${r.roladas} ${r.roladas === 1 ? "atrasada rolou" : "atrasadas rolaram"} para hoje`); atualizar(); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const ordenar = useMutation({
    mutationFn: (v: { rota: string; ids: string[] }) => api.call(api.client.PUT("/crm-campo/roteiro/{rota_id}/ordem", { params: { path: { rota_id: v.rota } }, body: { cliente_ids: v.ids } })),
    onSuccess: atualizar,
    onError: (e) => { toast(msgErroSimples(e), "erro"); atualizar(); },
  });
  const otimizar = useMutation({
    mutationFn: (rota: string) => api.call(api.client.POST("/crm-campo/roteiro/{rota_id}/otimizar", { params: { path: { rota_id: rota } } })),
    onSuccess: () => { toast("Visitas na melhor ordem do mapa"); atualizar(); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const pinos: PinoMapa[] = (dia?.paradas ?? []).filter((p) => p.lat != null && p.lng != null).map((p, i) => ({ id: p.id, lat: p.lat!, lng: p.lng!, rotulo: String(i + 1), titulo: p.nome, tom: p.visita_id && !p.em_andamento ? "feito" : undefined }));
  const editar = can("rotas.editar");
  return (
    <div className="crm-g-corpo" data-testid="crm-roteiro">
      <div className="toolbar">
        <Field label="Vendedor"><SelectBusca value={vend} onChange={(e) => setVend(e.target.value)} options={vends.data ?? []} placeholder="Selecione o vendedor" aria-label="Vendedor do roteiro" data-testid="crm-vendedor" /></Field>
        <div className="crm-semana" role="group" aria-label="Semana">
          <button type="button" className="btn" onClick={() => setSemana(maisDias(semana, -7))} aria-label="Semana anterior" data-testid="crm-semana-anterior"><ArrowLeft className="ic" /></button>
          <b className="num" data-testid="crm-semana-rotulo">{rot.data ? rotuloSemana(rot.data.de, rot.data.ate) : "…"}</b>
          <button type="button" className="btn" onClick={() => setSemana(maisDias(semana, 7))} aria-label="Próxima semana" data-testid="crm-semana-proxima"><ArrowRight className="ic" /></button>
          <button type="button" className="btn" onClick={() => { setSemana(segundaDe(hojeISO())); setDiaSel(hojeISO()); }}>Hoje</button>
        </div>
        {editar && <Button className="btn" carregando={gerar.isPending} disabled={!vend} onClick={() => gerar.mutate()} data-testid="crm-gerar"><Sparkle className="ic" />Gerar pela frequência</Button>}
      </div>
      <ErroApoio consultas={[[vends, "os vendedores"], [cfg, "o mapa"]]} />
      {estadoDaLista(rot, false) === "erro" ? <ErroCarregar q={rot} oque="o roteiro" /> : rot.isLoading || !vends.data ? <Spinner /> : !rot.data ? <Empty icon={<RouteIcon className="ic lg" />} title="Selecione um vendedor" text="O roteiro é gerado a partir da frequência de visita de cada cliente da carteira." /> : (
        <>
          <div className="crm-dias" role="group" aria-label="Dias da semana">
            {dias.map((d) => (
              <button type="button" key={d.data} className={`crm-dia ${d.atrasadas > 0 ? "atras" : ""} ${d.total > 0 && d.feitas === d.total ? "fim" : ""}`} aria-pressed={d.data === diaAtivo} onClick={() => setDiaSel(d.data)} data-testid="crm-dia">
                <span>{diaSem(d.data)}</span><b className="num">{d.data.slice(8)}</b><small className="num">{d.total === 0 ? "—" : d.feitas > 0 ? `${d.feitas}/${d.total}` : String(d.total)}</small>
              </button>
            ))}
          </div>
          {dia && dia.atrasadas > 0 && <div className="crm-aviso warn" role="status"><Warning className="ic" /><span><b>{dia.atrasadas} {dia.atrasadas === 1 ? "visita atrasada" : "visitas atrasadas"}</b> de dias anteriores foram incluídas neste dia e ficam em vermelho até serem realizadas.</span></div>}
          <div className="crm-g-duas">
            <div className="card crm-g-lista">
              <div className="crm-g-cab">
                <h3>{dia ? diaLongo(dia.data) : ""}<small>{dia && dia.total > 0 ? `${dia.total} ${dia.total === 1 ? "visita" : "visitas"} · ${numeroAte(dia.km, 3)} km · ~${Math.floor(dia.minutos / 60)} h ${String(dia.minutos % 60).padStart(2, "0")}` : "sem visitas"}</small></h3>
                <span className="crm-g-bt">
                  {dia?.rota_id && dia.total > 1 && <Button className="btn" carregando={otimizar.isPending} onClick={() => otimizar.mutate(dia.rota_id!)} data-testid="crm-otimizar"><MapTrifold className="ic" />Melhor ordem</Button>}
                  {dia && dia.data >= hojeISO() && <button type="button" className="btn primary" onClick={() => setAdicionar(dia.data)} data-testid="crm-adicionar-visita"><Plus className="ic" />Adicionar visita</button>}
                </span>
              </div>
              {!dia || dia.paradas.length === 0 ? <Empty icon={<RouteIcon className="ic lg" />} title="Sem visitas neste dia" text={dia && dia.data >= hojeISO() ? "Gere o roteiro pela frequência ou adicione uma visita." : undefined} /> : (
                <ListaOrdenavel
                  itens={dia.paradas}
                  id={(p: ParadaR) => p.cliente_id}
                  nome={(p) => p.nome}
                  travado={(p) => !!p.visita_id}
                  testid="crm-lista"
                  desabilitado={!editar || !dia.rota_id}
                  onMudou={(ids) => dia.rota_id && ordenar.mutate({ rota: dia.rota_id, ids })}
                  linha={(p, ctx) => {
                    const feita = !!p.visita_id && !p.em_andamento;
                    return (
                      <li key={p.id} ref={ctx.liRef} className={`rv ${feita ? "feito" : ""} ${p.atrasada && !feita ? "atrasada" : ""} ${ctx.arrastando ? "arrastando" : ""} ${ctx.alvo ? "alvo" : ""}`} data-testid="crm-visita" data-atrasada={p.atrasada && !feita ? "1" : "0"}>
                        {ctx.alca}
                        <span className="nn" aria-hidden="true">{feita ? <Check className="ic" weight="bold" /> : ctx.posicao}</span>
                        <span className="tx">
                          <b>{p.nome}</b>
                          <small>{[p.bairro, p.trecho_km > 0 ? `${numeroAte(p.trecho_km, 3)} km · ~${p.trecho_min} min` : "", feita && p.checkin_em ? `visitada ${fmtHora(p.checkin_em)}${p.duracao_min != null ? ` · ${p.duracao_min} min` : ""}` : ""].filter(Boolean).join(" · ")}</small>
                          <span className="crm-pills">
                            {p.atrasada && !feita && <span className="crm-pill d">Atrasada {p.atraso_dias} {p.atraso_dias === 1 ? "dia" : "dias"}</span>}
                            {feita && <span className={`crm-pill ${p.resultado === "pedido" ? "ok" : ""}`}>{p.resultado === "pedido" ? "Vendeu" : "Não vendeu"}</span>}
                            {p.em_andamento && <span className="crm-pill w">Em andamento</span>}
                            {p.curta && <span className="crm-pill w">Visita curta</span>}
                            {p.frequencia && <span className="crm-pill">{cap(p.frequencia)}</span>}
                            {!feita && p.dias_sem_compra != null && p.dias_sem_compra >= 30 && <span className="crm-pill w">Sem compra há {p.dias_sem_compra} dias</span>}
                          </span>
                        </span>
                        <button type="button" className="btn" onClick={() => setVer({ id: p.cliente_id, nome: p.nome })} aria-label={`Ver ${p.nome}`} data-testid="crm-ver-cliente"><UserFocus className="ic" />Ver</button>
                      </li>
                    );
                  }}
                />
              )}
              {!editar && <p className="crm-dica">Para alterar a ordem ou o dia, é necessária a permissão de editar rotas.</p>}
            </div>
            <div className="card crm-g-mapa">
              {!cfg.data ? <Spinner /> : pinos.length > 0 ? <Mapa pinos={pinos} altura={420} tilesUrl={cfg.data.tiles_url} atribuicao={cfg.data.atribuicao} rotulo={`Mapa do roteiro de ${dia ? diaSem(dia.data) : ""}`} /> : <Empty title="Sem pontos no mapa" text="Os clientes do dia ainda não têm o ponto marcado no mapa." />}
            </div>
          </div>
        </>
      )}
      <Cliente360Sheet clienteId={ver?.id ?? null} nome={ver?.nome} onFechar={() => setVer(null)} />
      {editar && <AdicionarVisitaSheet data={adicionar} vendedorId={vend} onFechar={() => setAdicionar(null)} />}
    </div>
  );
}

// ---------- Cobertura ----------

type Periodo = "semana" | "30" | "mes";
const intervaloDe = (p: Periodo) => {
  const hoje = hojeISO();
  if (p === "semana") return { de: segundaDe(hoje), ate: hoje };
  if (p === "mes") return { de: `${hoje.slice(0, 8)}01`, ate: hoje };
  return { de: maisDias(hoje, -30), ate: hoje };
};

function Barra({ pct, tom }: { pct: number; tom: "ok" | "w" }) {
  return <div className="cell-bar"><div className="l"><b className="num">{pct}%</b></div><div className={`crm-barra ${tom}`} role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct}><i style={{ width: `${pct}%` }} /></div></div>;
}
const tomDe = (pct: number) => (pct >= 75 ? "ok" : "w");

function CoberturaTab({ aoAgendar }: { aoAgendar: () => void }) {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const [periodo, setPeriodo] = useState<Periodo>("30");
  const [semCompra, setSemCompra] = useState("45");
  const [semVisita, setSemVisita] = useState("30");
  const [situacao, setSituacao] = useState<"nao_cobertos" | "sem_visita" | "sem_compra">("sem_compra");
  const [pag, setPag] = useState(1);
  const [vend, setVend] = useState("");
  const { de, ate } = intervaloDe(periodo);
  const sc = Math.max(1, Number(semCompra) || 45);
  const sv = Math.max(1, Number(semVisita) || 30);
  const vends = useFuncionariosOpcoes();
  const res = useQuery({ queryKey: ["crm", "positivacao", de, ate, sc, sv, vend], queryFn: () => api.call(api.client.GET("/crm-campo/positivacao", { params: { query: { de, ate, sem_compra_dias: sc, sem_visita_dias: sv, vendedor_id: vend || undefined } } })) });
  const lista = useQuery({ queryKey: ["crm", "nao-cobertos", de, ate, sc, sv, vend, situacao, pag], queryFn: () => api.call(api.client.GET("/crm-campo/positivacao/clientes", { params: { query: { de, ate, sem_compra_dias: sc, sem_visita_dias: sv, vendedor_id: vend || undefined, situacao, page: pag, per_page: 10 } } })) });
  const agendar = useMutation({
    mutationFn: (c: Schemas["ClienteNaoCoberto"]) => {
      let d = maisDias(hojeISO(), 1);
      while ([0, 6].includes(new Date(`${d}T12:00:00`).getDay())) d = maisDias(d, 1);
      return api.call(api.client.POST("/crm-campo/roteiro/adicionar", { body: { vendedor_id: c.vendedor.id, data: d, cliente_id: c.cliente_id, posicao: "melhor" } }));
    },
    onSuccess: (r) => { toast(`Visita incluída no roteiro de ${diaLongo(r.data)}`); void qc.invalidateQueries({ queryKey: ["crm"] }); aoAgendar(); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const eq = res.data?.equipe;
  const kpis = eq ? [
    { l: `Carteira positivada`, v: `${eq.positivados_pct}%`, m: `${eq.positivados} de ${eq.carteira} clientes`, w: eq.positivados_pct, t: tomDe(eq.positivados_pct), id: "positivada" },
    { l: "Carteira visitada", v: `${eq.visitados_pct}%`, m: `${eq.visitados} de ${eq.carteira} clientes`, w: eq.visitados_pct, t: tomDe(eq.visitados_pct), id: "visitada" },
    { l: `Sem visita há ${sv}+ dias`, v: String(eq.sem_visita), m: "clientes da carteira", id: "sem-visita" },
    { l: `Sem compra há ${sc}+ dias`, v: String(eq.sem_compra), m: `${eq.visitas_curtas} ${eq.visitas_curtas === 1 ? "visita curta" : "visitas curtas"} no período`, id: "sem-compra" },
  ] : [];
  const linhas: Vendedor[] = res.data?.vendedores ?? [];
  return (
    <div className="crm-g-corpo" data-testid="crm-cobertura">
      <div className="toolbar">
        <div className="seg" role="group" aria-label="Período">
          {([["semana", "Semana"], ["30", "30 dias"], ["mes", "Mês"]] as const).map(([v, l]) => <button type="button" key={v} aria-pressed={periodo === v} onClick={() => { setPeriodo(v); setPag(1); }} data-testid={`crm-periodo-${v}`}>{l}</button>)}
        </div>
        <Field label="Vendedor"><SelectBusca value={vend} onChange={(e) => { setVend(e.target.value); setPag(1); }} options={vends.data ?? []} placeholder="Todos" aria-label="Vendedor" /></Field>
        <Field label="Sem compra há (dias)"><Input kind="inteiro" value={semCompra} onChange={(e) => { setSemCompra(digits(e.target.value)); setPag(1); }} aria-label="Dias sem compra" data-testid="crm-sem-compra" /></Field>
        <Field label="Sem visita há (dias)"><Input kind="inteiro" value={semVisita} onChange={(e) => { setSemVisita(digits(e.target.value)); setPag(1); }} aria-label="Dias sem visita" data-testid="crm-sem-visita" /></Field>
      </div>
      <ErroApoio consultas={[[vends, "os vendedores"]]} />
      <CorpoDaLista q={res} oque="a cobertura">{() => (
        <>
          <div className="stats crm-kpis">
            {kpis.map((k) => (
              <div className="stat" key={k.id}><div className="l">{k.l}</div><div className="v num" data-testid={`crm-kpi-${k.id}`}>{k.v}</div><div className="crm-dica">{k.m}</div>{k.w != null && <div className={`crm-barra ${k.t}`}><i style={{ width: `${k.w}%` }} /></div>}</div>
            ))}
          </div>
          <div className="card crm-tabela">
            <h3 className="crm-h3">Por vendedor <small>{fmtDiaISO(de)} a {fmtDiaISO(ate)}</small></h3>
            {linhas.length === 0 ? <Empty title="Nenhuma carteira no período" text="Clientes entram na carteira de um vendedor no cadastro (campo Vendedor)." /> : (
              <TabelaResponsiva rotulo="Cobertura por vendedor" className="table-wrap"><table data-testid="crm-vendedores">
                <thead><tr><th>Vendedor</th><th className="r">Carteira</th><th>Positivada</th><th>Visitada</th><th className="r">Sem visita</th><th className="r">Sem compra</th><th className="r">Visitas curtas</th></tr></thead>
                <tbody>
                  {linhas.map((v) => (
                    <tr key={v.vendedor.id} data-testid="crm-vendedor-linha">
                      <td><b>{v.vendedor.nome}</b></td><td className="r num">{v.carteira}</td>
                      <td><Barra pct={v.positivados_pct} tom={tomDe(v.positivados_pct)} /><small className="num">{v.positivados} de {v.carteira}</small></td>
                      <td><Barra pct={v.visitados_pct} tom={tomDe(v.visitados_pct)} /><small className="num">{v.visitados} de {v.carteira}</small></td>
                      <td className="r num">{v.sem_visita}</td><td className="r num">{v.sem_compra}</td><td className="r num">{v.visitas_curtas > 0 ? <b className="crm-alerta">{v.visitas_curtas}</b> : 0}</td>
                    </tr>
                  ))}
                </tbody>
              </table></TabelaResponsiva>
            )}
          </div>
          <div className="card crm-tabela">
            <div className="crm-g-cab">
              <h3 className="crm-h3">Clientes sem cobertura <small>{lista.data?.total ?? 0} {(lista.data?.total ?? 0) === 1 ? "cliente" : "clientes"}</small></h3>
              <Select value={situacao} onChange={(e) => { setSituacao(e.target.value as typeof situacao); setPag(1); }} options={[{ value: "sem_compra", label: `Sem compra há ${sc}+ dias (reativar)` }, { value: "sem_visita", label: `Sem visita há ${sv}+ dias` }, { value: "nao_cobertos", label: "Sem visita e sem compra no período" }]} aria-label="Situação" data-testid="crm-situacao" />
            </div>
            {estadoDaLista(lista, false) === "erro" ? <ErroCarregar q={lista} oque="os clientes sem cobertura" /> : !lista.data ? <Spinner /> : lista.data.items.length === 0 ? <Empty title="Nenhum cliente nesta lista" text="Toda a carteira está coberta para o filtro selecionado." /> : (
              <TabelaResponsiva rotulo="Clientes sem cobertura" className="table-wrap"><table data-testid="crm-nao-cobertos">
                <thead><tr><th>Cliente</th><th>Vendedor</th><th className="r">Sem compra</th><th className="r">Sem visita</th><ThAcoes /></tr></thead>
                <tbody>
                  {lista.data.items.map((c) => (
                    <tr key={c.cliente_id}>
                      <td><b>{c.nome}</b>{c.frequencia && <small> · {cap(c.frequencia)}</small>}</td><td>{c.vendedor.nome}</td>
                      <td className="r num">{c.dias_sem_compra != null ? `${c.dias_sem_compra} dias` : "nunca comprou"}</td>
                      <td className="r num">{c.dias_sem_visita != null ? `${c.dias_sem_visita} dias` : "nunca visitado"}</td>
                      <td className="r">{can("rotas.editar") && <button type="button" className="btn" disabled={agendar.isPending} onClick={() => agendar.mutate(c)} data-testid="crm-agendar">Agendar</button>}</td>
                    </tr>
                  ))}
                </tbody>
              </table></TabelaResponsiva>
            )}
            <Paginacao pagina={pag} total={lista.data?.total ?? 0} tamanho={10} paginar={setPag} />
            {can("rotas.editar") && <p className="crm-dica">«Agendar» inclui o cliente no roteiro do vendedor, no próximo dia útil, na melhor posição.</p>}
          </div>
        </>
      )}</CorpoDaLista>
    </div>
  );
}

// ---------- Frequências ----------

function FrequenciasTab() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const vends = useFuncionariosOpcoes();
  const [vend, setVend] = useState("");
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q.trim(), 250);
  const [sem, setSem] = useState(false);
  const [pag, setPag] = usePaginaQueReinicia(busca);
  const lista = useQuery({ queryKey: ["crm", "frequencias", vend, busca, sem, pag], queryFn: () => api.call(api.client.GET("/crm-campo/frequencias", { params: { query: { vendedor_id: vend || undefined, q: busca || undefined, sem_frequencia: sem, page: pag, per_page: 15 } } })) });
  const editar = can("rotas.editar");
  const salvar = useMutation({
    mutationFn: (v: { id: string; frequencia: "semanal" | "quinzenal" | "mensal" | ""; dia?: number | null }) => v.frequencia
      ? api.call(api.client.PUT("/crm-campo/clientes/{cliente_id}/frequencia", { params: { path: { cliente_id: v.id } }, body: { frequencia: v.frequencia, dia_semana: v.dia ?? undefined } }))
      : api.call(api.client.DELETE("/crm-campo/clientes/{cliente_id}/frequencia", { params: { path: { cliente_id: v.id } } })),
    // também no erro: um 404 (cliente excluído nesse meio tempo) tira a linha da lista
    onSettled: () => void qc.invalidateQueries({ queryKey: ["crm", "frequencias"] }),
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const aplicar = useMutation({
    mutationFn: () => api.call(api.client.POST("/crm-campo/frequencias/aplicar-sugestoes", { body: { vendedor_id: vend } })),
    onSuccess: (r) => { toast(r.aplicadas === 0 ? "Todos os clientes já têm frequência" : `${r.aplicadas} ${r.aplicadas === 1 ? "cliente recebeu" : "clientes receberam"} a frequência sugerida`); void qc.invalidateQueries({ queryKey: ["crm"] }); },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  // segunda a sábado (dia_semana 1–6; o domingo não entra): o texto vem de NOMES_DIA_SEMANA (QUAL-29)
  const DIAS = [1, 2, 3, 4, 5, 6].map((d) => ({ value: String(d), label: capitalizar(NOMES_DIA_SEMANA[d]) }));
  return (
    <div className="crm-g-corpo" data-testid="crm-frequencias">
      <div className="toolbar">
        <Field label="Vendedor"><SelectBusca value={vend} onChange={(e) => { setVend(e.target.value); setPag(1); }} options={vends.data ?? []} placeholder="Todos" aria-label="Vendedor" data-testid="crm-freq-vendedor" /></Field>
        <Field como="div" label="Buscar cliente"><ComMicrofone aoTexto={setQ}><Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Nome ou CPF/CNPJ" aria-label="Buscar cliente" /></ComMicrofone></Field>
        <label className="rt-op"><input type="checkbox" checked={sem} onChange={(e) => { setSem(e.target.checked); setPag(1); }} data-testid="crm-freq-sem" /><span>Só sem frequência</span></label>
        {editar && <Button className="btn" carregando={aplicar.isPending} disabled={!vend} onClick={() => aplicar.mutate()} data-testid="crm-aplicar-sugestoes"><Sparkle className="ic" />Aplicar sugestões{vend ? "" : " (selecione o vendedor)"}</Button>}
      </div>
      <ErroApoio consultas={[[vends, "os vendedores"]]} />
      <div className="card crm-tabela">
        {estadoDaLista(lista, false) === "erro" ? <ErroCarregar q={lista} oque="as frequências" /> : !lista.data ? <Spinner /> : lista.data.items.length === 0 ? <Empty title="Nenhum cliente" text="Ajuste os filtros." /> : (
          <TabelaResponsiva rotulo="Frequências de visita" className="table-wrap"><table data-testid="crm-freq-tabela">
            <thead><tr><th>Cliente</th><th>Vendedor</th><th>Frequência</th><th>Dia</th><th>Sugerida pelo histórico</th><th>Última compra</th></tr></thead>
            <tbody>
              {lista.data.items.map((c) => (
                <tr key={c.cliente_id} data-testid="crm-freq-linha">
                  <td><b>{c.nome}</b><small> {[c.bairro, c.cidade].filter(Boolean).join(" · ")}</small></td>
                  <td>{c.vendedor?.nome ?? "—"}</td>
                  <td><Select value={c.frequencia} disabled={!editar} placeholder="Fora do roteiro" options={FREQ} aria-label={`Frequência de ${c.nome}`} data-testid="crm-freq-select" onChange={(e) => salvar.mutate({ id: c.cliente_id, frequencia: e.target.value as "semanal" | "quinzenal" | "mensal" | "", dia: c.dia_semana })} /></td>
                  <td><Select value={c.dia_semana ? String(c.dia_semana) : ""} disabled={!editar || !c.frequencia} placeholder="Qualquer" options={DIAS} aria-label={`Dia da visita de ${c.nome}`} onChange={(e) => c.frequencia && salvar.mutate({ id: c.cliente_id, frequencia: c.frequencia as "semanal" | "quinzenal" | "mensal", dia: e.target.value ? Number(e.target.value) : null })} /></td>
                  <td><span className="crm-pill">{cap(c.sugerida)}</span></td>
                  <td className="num">{fmtDiaISO(c.ultima_compra, "nunca")}</td>
                </tr>
              ))}
            </tbody>
          </table></TabelaResponsiva>
        )}
        <Paginacao pagina={pag} total={lista.data?.total ?? 0} tamanho={15} paginar={setPag} />
      </div>
      <p className="crm-dica">Cliente sem frequência não entra no roteiro automático. A sugestão é calculada pelo intervalo médio entre as compras dos últimos 180 dias (até 10 dias: semanal; até 21: quinzenal; acima: mensal).</p>
    </div>
  );
}

/** Vendas › CRM de campo: o roteiro da semana, a cobertura da carteira, as metas e o ranking, o painel do dia e a frequência de visita dos clientes. */
export function CrmCampo() {
  const [aba, setAba] = useState<"roteiro" | "cobertura" | "metas" | "painel" | "mapa" | "oportunidades" | "execucao" | "frequencias" | "cadencias">(() => (typeof window !== "undefined" && new URLSearchParams(window.location.search).get("aba") === "cadencias" ? "cadencias" : "roteiro"));
  const itens = useMemo(() => [{ value: "roteiro" as const, label: "Roteiro" }, { value: "cobertura" as const, label: "Cobertura" }, { value: "metas" as const, label: "Metas e ranking" }, { value: "painel" as const, label: "Painel do dia" }, { value: "mapa" as const, label: "Mapa da carteira" }, { value: "oportunidades" as const, label: "Oportunidades" }, { value: "execucao" as const, label: "Execução no ponto de venda" }, { value: "frequencias" as const, label: "Frequências" }, { value: "cadencias" as const, label: "Cadências" }], []);
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>CRM de campo</h1>
        </div>
      </div>
      <VendasTabs />
      <Tabs className="reveal" items={itens} value={aba} onChange={setAba} />
      {aba === "roteiro" ? <RoteiroTab /> : aba === "cobertura" ? <CoberturaTab aoAgendar={() => undefined} /> : aba === "metas" ? <MetasTab /> : aba === "painel" ? <PainelTab /> : aba === "mapa" ? <Suspense fallback={<Spinner />}><MapaCarteiraTab /></Suspense> : aba === "oportunidades" ? <OportunidadesTab /> : aba === "execucao" ? <ExecucaoTab /> : aba === "cadencias" ? <CadenciasTab /> : <FrequenciasTab />}
    </>
  );
}
