import { ApiError, type Schemas } from "@nitrous/api-client";
import { MapPin } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { api, useCan } from "../../lib/session";
import { Mapa, type PinoMapa } from "../../ui/Mapa";
import { Button, Empty, Field, Input, Select, Spinner, useToast } from "../../ui/ui";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { fmtDiaSemanaMes } from "../../lib/datas";
import { msgErroSimples } from "../../lib/erro";
import "../campo/crm-campo.css";
import "../campo/crm-campo-f2.css";
import "./crm-campo-gestor.css";
import "./rotas-visita.css";
import "./crm-campo-mapa.css";
import { SelectBusca } from "../../ui/SelectBusca";

type Cli = Schemas["ClienteMapa"];
type Sit = Cli["situacao"];

const TOM: Record<Sit, PinoMapa["tom"]> = { positivado: "feito", sem_compra: "cont", em_risco: "risco", sem_visita: "novo", regular: undefined };
const ROTULO: Record<Sit, string> = { positivado: "Positivado no mês", sem_compra: "Sem compra", em_risco: "Em risco", sem_visita: "Sem visita", regular: "Em dia" };
const COR: Record<Sit, string> = { positivado: "var(--success)", sem_compra: "var(--warning)", em_risco: "var(--danger)", sem_visita: "var(--info)", regular: "var(--text-3)" };
const SITS: Sit[] = ["positivado", "sem_compra", "em_risco", "sem_visita", "regular"];
const LIMITE_LOTE = 100;
const dataBr = (s: string) => fmtDiaSemanaMes(`${s}T12:00:00`, "long");

/** Vendas › CRM de campo › Mapa da carteira (CRM-G06): clientes por situação, prospecções abertas e buracos de cobertura; agenda em lote para a rota. Só endereços, nunca a posição do vendedor. */
export default function MapaCarteiraTab() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  // erro-silencioso: só as opções do filtro de vendedor; sem elas o mapa mostra a carteira toda
  const vends = useFuncionariosOpcoes();
  // erro-silencioso: só o limite e a janela do agendamento; sem a configuração o agendamento em lote usa os padrões
  const cfg = useQuery({ queryKey: ["rotas-visita", "config"], queryFn: () => api.call(api.client.GET("/rotas-visita/config")), staleTime: 60_000 });
  const [vend, setVend] = useState("");
  const [cidade, setCidade] = useState("");
  const [bairro, setBairro] = useState("");
  const [curva, setCurva] = useState<"" | "A" | "B" | "C">("");
  const [situacao, setSituacao] = useState<"" | Sit>("");
  const [amanha, setAmanha] = useState(false);
  const [sel, setSel] = useState<Set<string>>(new Set());
  const [dia, setDia] = useState("");
  const [foco, setFoco] = useState<string | null>(null);
  const [mostrar, setMostrar] = useState(50);
  const q = useQuery({
    queryKey: ["crm", "mapa-carteira", vend, cidade, bairro, curva, situacao, amanha],
    queryFn: () => api.call(api.client.GET("/crm-campo/mapa-carteira", { params: { query: { vendedor_id: vend || undefined, cidade: cidade || undefined, bairro: bairro || undefined, curva: curva || undefined, situacao: situacao || undefined, rota_amanha: amanha || undefined } } })),
    placeholderData: (a) => a,
  });
  const m = q.data;
  const diaAgenda = dia || m?.amanha || "";
  const pinos = useMemo<PinoMapa[]>(() => {
    if (!m) return [];
    return [
      ...m.clientes.map((c) => ({ id: `c:${c.id}`, lat: c.lat, lng: c.lng, rotulo: c.curva || "·", tom: TOM[c.situacao], sel: sel.has(c.id), titulo: `${c.nome} · ${ROTULO[c.situacao]}${c.curva ? ` · curva ${c.curva}` : ""}${c.na_rota_amanha ? " · na rota de amanhã" : ""}` })),
      ...m.prospeccoes.map((p) => ({ id: `p:${p.id}`, lat: p.lat, lng: p.lng, rotulo: "P", tom: "agora" as const, titulo: `Prospecção: ${p.nome}${p.bairro ? ` · ${p.bairro}` : ""}` })),
      ...m.buracos.map((b) => ({ id: `b:${b.bairro}`, lat: b.lat, lng: b.lng, rotulo: String(b.prospeccoes), tom: "buraco" as const, titulo: `Sem cliente em ${b.bairro}: ${b.prospeccoes} ${b.prospeccoes === 1 ? "prospecção aberta" : "prospecções abertas"}` })),
    ];
  }, [m, sel]);
  const porId = useMemo(() => new Map((m?.clientes ?? []).map((c) => [c.id, c])), [m]);
  const alternar = (id: string) => setSel((s) => { const n = new Set(s); if (n.has(id)) n.delete(id); else n.add(id); return n; });
  // o toque no pino só mostra o cliente; escolher para agendar é pela caixa da lista ou pelo botão do cartão
  const aoTocar = (pid: string) => setFoco(pid);
  // o que sumiu do mapa (filtro ou nova leitura) sai da escolha: o rótulo e o envio contam só o que está na lista
  const escolhidos = useMemo(() => [...sel].filter((id) => porId.has(id)), [sel, porId]);
  const agendar = useMutation({
    mutationFn: () => api.call(api.client.POST("/crm-campo/mapa-carteira/agendar", { body: { data: diaAgenda, cliente_ids: escolhidos } })),
    onSuccess: (r) => {
      toast(`${r.agendados} ${r.agendados === 1 ? "cliente agendado" : "clientes agendados"} para ${dataBr(r.data)}${r.ja_na_rota.length ? ` (${r.ja_na_rota.length} já estavam na rota)` : ""}`);
      setSel(new Set());
      void qc.invalidateQueries({ queryKey: ["crm"] });
    },
    onError: (e) => toast(msgErroSimples(e), "erro"),
  });
  const clientes = m?.clientes ?? [];
  const todosMarcados = clientes.length > 0 && clientes.slice(0, LIMITE_LOTE).every((c) => sel.has(c.id));
  const marcarTodos = () => setSel(todosMarcados ? new Set() : new Set(clientes.slice(0, LIMITE_LOTE).map((c) => c.id)));
  const focoCli = foco?.startsWith("c:") ? porId.get(foco.slice(2)) : undefined;
  const focoTexto = foco && !focoCli ? pinos.find((p) => p.id === foco)?.titulo : undefined;
  const podeAgendar = can("rotas.editar") || can("rotas.visitar");
  const t = m?.totais;

  return (
    <div className="crm-g-corpo" data-testid="crm-mapa-carteira">
      <div className="toolbar mc-filtros">
        {can("rotas.ver") && <Field label="Vendedor"><SelectBusca value={vend} onChange={(e) => setVend(e.target.value)} placeholder="Todos" options={vends.data ?? []} aria-label="Vendedor do mapa" data-testid="mapa-vendedor" /></Field>}
        <Field label="Cidade"><Select value={cidade} onChange={(e) => { setCidade(e.target.value); setBairro(""); }} placeholder="Todas" options={(m?.cidades ?? []).map((x) => ({ value: x, label: x }))} aria-label="Cidade" data-testid="mapa-cidade" /></Field>
        <Field label="Bairro"><Select value={bairro} onChange={(e) => setBairro(e.target.value)} placeholder="Todos" options={(m?.bairros ?? []).map((x) => ({ value: x, label: x }))} aria-label="Bairro" data-testid="mapa-bairro" /></Field>
        <Field label="Curva ABC"><Select value={curva} onChange={(e) => setCurva(e.target.value as typeof curva)} placeholder="Todas" options={[{ value: "A", label: "A" }, { value: "B", label: "B" }, { value: "C", label: "C" }]} aria-label="Curva ABC" data-testid="mapa-curva" /></Field>
        <Field label="Situação"><Select value={situacao} onChange={(e) => setSituacao(e.target.value as typeof situacao)} placeholder="Todas" options={SITS.map((s) => ({ value: s, label: ROTULO[s] }))} aria-label="Situação do cliente" data-testid="mapa-situacao" /></Field>
        <label className="rt-op mc-amanha"><input type="checkbox" checked={amanha} onChange={(e) => setAmanha(e.target.checked)} data-testid="mapa-amanha" /><span>Na rota de amanhã</span></label>
      </div>

      {q.isLoading && !m ? <Spinner /> : !m || !t ? <Empty title="Mapa indisponível" text={q.error instanceof ApiError ? q.error.message : "Não foi possível carregar o mapa agora."} /> : (
        <div className="crm-g-duas mc-duas">
          <div className="card crm-g-mapa">
            <div className="crm-g-cab"><h3>Mapa da carteira<small>só os endereços dos clientes e das prospecções, nunca a posição dos vendedores</small></h3></div>
            <div className="pn-leg mc-leg" data-testid="mapa-legenda">
              {SITS.map((s) => <span key={s}><i style={{ ["--c" as string]: COR[s] }} />{ROTULO[s]} <b className="num" data-testid={`mapa-total-${s}`}>{{ positivado: t.positivados, sem_compra: t.sem_compra, em_risco: t.em_risco, sem_visita: t.sem_visita, regular: t.regulares }[s]}</b></span>)}
              <span><i style={{ ["--c" as string]: "var(--accent)" }} />Prospecção aberta <b className="num" data-testid="mapa-total-prospeccoes">{m.prospeccoes.length}</b></span>
              <span><i className="o" style={{ ["--c" as string]: "var(--danger)" }} />Bairro sem cliente <b className="num" data-testid="mapa-total-buracos">{m.buracos.length}</b></span>
            </div>
            {!cfg.data ? <Spinner /> : pinos.length > 0 ? <Mapa pinos={pinos} trajeto={false} agrupar altura={440} tilesUrl={cfg.data.tiles_url} atribuicao={cfg.data.atribuicao} rotulo="Mapa da carteira de clientes" aoTocarPino={aoTocar} /> : <Empty icon={<MapPin className="ic lg" />} title="Nada no mapa com estes filtros" text="Altere os filtros ou marque o ponto dos clientes em Rotas de visita." />}
            {t.sem_vendedor > 0 && <p className="crm-dica" data-testid="mapa-sem-vendedor">{t.sem_vendedor} {t.sem_vendedor === 1 ? "cliente ativo está" : "clientes ativos estão"} sem vendedor: fora do mapa e das rotas.</p>}
            {t.sem_ponto > 0 && <p className="crm-dica" data-testid="mapa-sem-ponto">{t.sem_ponto} {t.sem_ponto === 1 ? "cliente não aparece" : "clientes não aparecem"}: sem ponto no mapa (marque em Rotas de visita).</p>}
            {m.truncado && <p className="crm-dica">A carteira excedeu o limite de pontos do mapa: use os filtros para ver os demais.</p>}
            {(focoCli || focoTexto) && (
              <div className="mc-foco" data-testid="mapa-foco" aria-live="polite">
                {focoCli ? <><b>{focoCli.nome}</b><span>{[focoCli.vendedor.nome, focoCli.bairro, ROTULO[focoCli.situacao], focoCli.dias_sem_compra != null ? `última compra há ${focoCli.dias_sem_compra} dias` : "nunca comprou", focoCli.dias_sem_visita != null ? `última visita há ${focoCli.dias_sem_visita} dias` : "sem visita registrada", focoCli.curva ? `curva ${focoCli.curva}` : ""].filter(Boolean).join(" · ")}</span>{podeAgendar && <button type="button" className="btn" onClick={() => alternar(focoCli.id)} data-testid="mapa-foco-selecionar">{sel.has(focoCli.id) ? "Remover do agendamento" : "Selecionar para agendar"}</button>}</> : <span>{focoTexto}</span>}
              </div>
            )}
          </div>

          <div className="card crm-g-lista">
            <div className="crm-g-cab"><h3>Clientes<small>{clientes.length} {clientes.length === 1 ? "no mapa" : "no mapa"}{t.na_rota_amanha > 0 ? ` · ${t.na_rota_amanha} na rota de amanhã` : ""}</small></h3>
              {clientes.length > 0 && podeAgendar && <label className="rt-op mc-todos"><input type="checkbox" checked={todosMarcados} onChange={marcarTodos} data-testid="mapa-marcar-todos" /><span>{clientes.length > LIMITE_LOTE ? `Os primeiros ${LIMITE_LOTE}` : "Todos"}</span></label>}
            </div>
            {clientes.length === 0 ? <p className="muted">Nenhum cliente com estes filtros.</p> : (
              <div className="rv-sel" data-testid="mapa-lista">
                {clientes.slice(0, mostrar).map((c) => (
                  <label key={c.id} data-testid="mapa-cliente">
                    {podeAgendar ? <input type="checkbox" checked={sel.has(c.id)} onChange={() => alternar(c.id)} aria-label={`Selecionar ${c.nome}`} /> : <span />}
                    <b><i className="mc-bola" style={{ ["--c" as string]: COR[c.situacao] }} aria-hidden="true" />{c.nome}{c.curva && <span className="mc-curva">{c.curva}</span>}</b>
                    <small>{[ROTULO[c.situacao], c.bairro, c.dias_sem_compra != null ? `compra há ${c.dias_sem_compra} d` : "nunca comprou", c.na_rota_amanha ? "na rota de amanhã" : ""].filter(Boolean).join(" · ")}</small>
                  </label>
                ))}
                {clientes.length > mostrar && <button type="button" className="btn" onClick={() => setMostrar((n) => n + 50)}>Ver mais ({clientes.length - mostrar})</button>}
              </div>
            )}
            {podeAgendar && (
              <div className="mc-lote" data-testid="mapa-lote">
                <Field label="Agendar para"><Input kind="data" type="date" value={diaAgenda} min={m.hoje} onChange={(e) => setDia(e.target.value)} aria-label="Dia da rota" data-testid="mapa-dia" /></Field>
                <Button className="btn primary" disabled={escolhidos.length === 0 || escolhidos.length > LIMITE_LOTE || !diaAgenda || diaAgenda < m.hoje} carregando={agendar.isPending} onClick={() => agendar.mutate()} data-testid="mapa-agendar">Agendar {escolhidos.length > 0 ? `${escolhidos.length} ` : ""}na rota</Button>
                <span className="crm-dica">{escolhidos.length > LIMITE_LOTE ? `Selecione no máximo ${LIMITE_LOTE} por vez.` : "Cada cliente entra na rota do seu vendedor, na melhor posição."}</span>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
