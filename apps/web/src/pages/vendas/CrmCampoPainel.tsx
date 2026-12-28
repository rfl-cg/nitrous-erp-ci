import type { Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, MapPin, Warning } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { hojeISO } from "../../lib/datas";
import { brl, iniciais } from "../../lib/format";
import { api } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Mapa, type PinoMapa } from "../../ui/Mapa";
import { Empty, Field, Input, Spinner } from "../../ui/ui";
import { ErroApoio } from "../../ui/ErroCarregar";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import "../campo/crm-campo.css";
import "../campo/crm-campo-f2.css";
import "./crm-campo-gestor.css";

type Ponto = Schemas["PontoPainel"];
const TOM: Record<Ponto["estado"], PinoMapa["tom"]> = { feita: "feito", em_andamento: "agora", contestada: "cont", pendente: undefined };
const ROTULO: Record<Ponto["estado"], string> = { feita: "Concluída", em_andamento: "Em visita", contestada: "Contestada", pendente: "Pendente" };

/** Vendas › CRM de campo › Painel do dia: o dia ao vivo do supervisor. Só os pontos de check-in e os endereços pendentes; nunca o trajeto. */
export function PainelTab() {
  const [data, setData] = useState(hojeISO());
  const ehHoje = data === hojeISO();
  const cfg = useQuery({ queryKey: ["rotas-visita", "config"], queryFn: () => api.call(api.client.GET("/rotas-visita/config")), staleTime: 60_000 });
  const q = useQuery({
    queryKey: ["crm", "painel", data],
    refetchInterval: ehHoje ? 60_000 : false,
    queryFn: () => api.call(api.client.GET("/crm-campo/painel", { params: { query: { data } } })),
  });
  const p = q.data;
  const pinos: PinoMapa[] = (p?.pontos ?? []).map((x) => ({ id: x.id, lat: x.lat, lng: x.lng, rotulo: iniciais(x.vendedor), tom: TOM[x.estado], titulo: `${x.cliente} · ${x.vendedor} · ${ROTULO[x.estado]}${x.hora ? ` às ${x.hora}` : ""}` }));
  const k = p?.kpis;
  return (
    <div className="crm-g-corpo" data-testid="crm-painel">
      <div className="toolbar">
        <Field label="Dia"><Input kind="data" type="date" value={data} max={hojeISO()} onChange={(e) => e.target.value && setData(e.target.value)} aria-label="Dia do painel" data-testid="painel-data" /></Field>
        <button type="button" className="btn" onClick={() => void q.refetch()} data-testid="painel-atualizar"><ArrowsClockwise className="ic" />Atualizar{ehHoje ? " (a cada minuto)" : ""}</button>
      </div>
      <ErroApoio consultas={[[cfg, "o mapa"]]} />
      <CorpoDaLista q={q} oque="o painel do dia" vazio={!p || !k ? <Empty title="Painel indisponível" text="Não foi possível carregar o painel agora." /> : null}>{() => p && k && (
        <>
          <div className="stats pn-kpis">
            <div className="stat"><div className="l">Visitas realizadas</div><div className="v num" data-testid="painel-feitas">{k.visitas_feitas}<span className="muted"> de {k.visitas_planejadas}</span></div><span className="crm-dica">{k.visitas_pct}%{k.em_andamento > 0 ? ` · ${k.em_andamento} em visita agora` : ""}</span><div className={`mt-track s ${k.visitas_pct >= 60 || k.visitas_planejadas === 0 ? "ok" : "w"}`} style={{ marginTop: 8 }}><i style={{ transform: `scaleX(${Math.min(100, k.visitas_pct) / 100})` }} /></div></div>
            <div className="stat"><div className="l">Pedidos</div><div className="v num" data-testid="painel-pedidos">{k.pedidos}</div><span className="crm-dica">{brl(k.pedidos_valor)} · ticket {brl(k.ticket)}</span></div>
            <div className="stat"><div className="l">Visitas contestadas</div><div className="v num" style={k.contestadas > 0 ? { color: "var(--danger)" } : undefined} data-testid="painel-contestadas">{k.contestadas}</div><span className="crm-dica">{k.curtas} {k.curtas === 1 ? "curta" : "curtas"} · {k.sem_checkout} sem check-out</span></div>
            <div className="stat"><div className="l">Carteira positivada (mês)</div><div className="v num" data-testid="painel-positivacao">{p.positivacao.equipe.positivados_pct}%</div><span className="crm-dica">{p.positivacao.equipe.positivados} de {p.positivacao.equipe.carteira} · visitada {p.positivacao.equipe.visitados_pct}%</span></div>
          </div>
          <div className="pn-duas">
            <div className="card pn-card">
              <h3>Check-ins no mapa<small>apenas o ponto de cada check-in, nunca o trajeto do vendedor</small></h3>
              {!cfg.data ? <Spinner /> : pinos.length > 0 ? <Mapa pinos={pinos} trajeto={false} altura={400} tilesUrl={cfg.data.tiles_url} atribuicao={cfg.data.atribuicao} rotulo="Mapa dos check-ins do dia" /> : <Empty icon={<MapPin className="ic lg" />} title="Sem pontos no mapa" text="Ainda não há check-ins neste dia." />}
              <div className="pn-leg"><span><i style={{ ["--c" as string]: "var(--success)" }} />Visita realizada</span><span><i style={{ ["--c" as string]: "var(--accent)" }} />Em visita</span><span><i style={{ ["--c" as string]: "var(--warning)" }} />Contestada</span><span><i className="o" style={{ ["--c" as string]: "var(--text-3)" }} />Pendente (endereço do cliente)</span></div>
            </div>
            <div className="card pn-card" data-testid="painel-vendedores">
              <h3>Vendedores<small>{p.vendedores.length} {p.vendedores.length === 1 ? "com rota ou visita" : "com rota ou visita"} neste dia</small></h3>
              {p.vendedores.length === 0 ? <p className="crm-vazio">Nenhum vendedor com rota neste dia.</p> : p.vendedores.map((v) => {
                const pct = v.planejadas > 0 ? Math.round((v.feitas * 100) / v.planejadas) : 0;
                return (
                  <div className="pn-vend" key={v.vendedor.id} data-testid="painel-vendedor">
                    <span className="pn-ini" aria-hidden="true">{iniciais(v.vendedor.nome)}</span>
                    <div>
                      <b>{v.vendedor.nome} <span className="muted num" style={{ fontWeight: 400 }}>{v.feitas} de {v.planejadas}</span></b>
                      <small>{v.em_visita ? `Em visita · ${v.em_visita_min ?? 0} min · ${v.em_visita}` : v.ultimo_checkin ? `Último check-in às ${v.ultimo_checkin}` : "Ainda sem check-in"}{v.pedidos > 0 ? ` · ${v.pedidos} ${v.pedidos === 1 ? "pedido" : "pedidos"}` : ""}</small>
                      <div className={`mt-track s ${pct >= 60 || v.planejadas === 0 ? "ok" : "w"}`}><i style={{ transform: `scaleX(${Math.min(100, pct) / 100})` }} /></div>
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
          <div className="pn-duas">
            <div className="card crm-tabela">
              <h3 className="crm-h3">Pedidos do dia <small>{k.pedidos} · {brl(k.pedidos_valor)}</small></h3>
              {p.pedidos.length === 0 ? <Empty title="Nenhum pedido neste dia" /> : (
                <TabelaResponsiva rotulo="Pedidos do dia" className="table-wrap"><table data-testid="painel-pedidos-tabela">
                  <thead><tr><th>Nº</th><th>Cliente</th><th>Vendedor</th><th>Hora</th><th className="r">Itens</th><th className="r">Total</th></tr></thead>
                  <tbody>{p.pedidos.map((x) => <tr key={x.pedido_id}><td className="num">{x.numero}</td><td>{x.cliente}</td><td>{x.vendedor}</td><td className="num">{x.hora}</td><td className="r num">{x.itens}</td><td className="r num"><b>{brl(x.total)}</b></td></tr>)}</tbody>
                </table></TabelaResponsiva>
              )}
            </div>
            <div className="card pn-card" data-testid="painel-alertas">
              <h3>Alertas do dia<small>{p.alertas.length} · sinalizam para acompanhamento, sem bloquear</small></h3>
              {p.alertas.length === 0 ? <p className="crm-vazio">Nenhuma visita fora do local, muito curta ou sem check-out.</p> : p.alertas.map((a) => (
                <div className={`pn-flag ${a.tipo}`} key={`${a.tipo}-${a.visita_id}`} data-testid="painel-alerta">
                  <Warning className="ic" />
                  <div><b>{a.tipo === "contestada" ? "Visita fora do local" : a.tipo === "curta" ? "Visita curta" : "Sem check-out"}</b><small>{a.vendedor} · {a.texto}</small></div>
                </div>
              ))}
              {p.alertas.some((a) => a.tipo === "contestada") && <Link className="btn" to="/vendas/rotas-visita" data-testid="painel-ver-contestadas">Ver contestadas</Link>}
            </div>
          </div>
        </>
      )}</CorpoDaLista>
    </div>
  );
}
