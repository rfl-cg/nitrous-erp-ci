// CEL-07: visão de celular de Vendas › CRM de campo (`/vendas/crm-campo`), usando os moldes de `ui/celular/`
// e os hooks compartilhados em `crm-campo-dados.ts`. Carrega em chunk separado: computador e tablet não baixam este arquivo.
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Check, MapTrifold, Path as RouteIcon, Plus, Sparkle, UserFocus, Warning } from "@phosphor-icons/react";
import { lazy, Suspense, useEffect, useMemo, useState } from "react";
import { fmtDiaISO, fmtHora, hojeISO, somaDias } from "../../lib/datas";
import { contagem, digits } from "../../lib/format";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { numeroAte } from "../../lib/numeros";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Mapa, type PinoMapa } from "../../ui/Mapa";
import { ComMicrofone } from "../../ui/Microfone";
import { Paginacao } from "../../ui/Paginacao";
import { SelectBusca } from "../../ui/SelectBusca";
import { Button, Empty, Field, Input, Select, Spinner, Tabs } from "../../ui/ui";
import { EsqueletoLista } from "../../ui/celular/Estados";
import { Secao } from "../../ui/celular/Secao";
import { AdicionarVisitaSheet } from "../campo/AdicionarVisita";
import { Cliente360Sheet } from "../campo/Cliente360";
import { ListaOrdenavel } from "../campo/ListaOrdenavel";
import { CadenciasTab } from "./CrmCampoCadencias";
import { ExecucaoTab } from "./CrmCampoExec";
import { MetasTab } from "./CrmCampoMetas";
import { OportunidadesTab } from "./CrmCampoOport";
import { PainelTab } from "./CrmCampoPainel";
import { capTexto, DIAS_SEMANA_OPCOES, diaLongo, diaSem, FREQ_OPCOES, kpisCobertura, rotuloSemana, segundaDe, selecionarDiaRoteiro, tomCobertura, useCoberturaGestor, useCrmConfig, useFrequenciasGestor, useFrequenciasQuery, useNaoCobertosQuery, usePositivacaoQuery, useRoteiroGestor, useRoteiroQuery, type ParadaRoteiro } from "./crm-campo-dados";
import "../campo/crm-campo.css";
import "./crm-campo-gestor.css";
import "./entregas-gestor-celular.css";

const MapaCarteiraTab = lazy(() => import("./CrmCampoMapa"));

function RoteiroCelular() {
  const r = useRoteiroGestor();
  const { vend, setVend } = r;
  const vends = useFuncionariosOpcoes();
  const cfg = useCrmConfig();
  useEffect(() => { if (!vend && vends.data?.length) setVend(vends.data[0]!.value); }, [vend, vends.data, setVend]);
  const rot = useRoteiroQuery(vend, r.semana);
  const { dias, diaAtivo, dia } = selecionarDiaRoteiro(rot.data?.dias, r.diaSel);
  const pinos: PinoMapa[] = (dia?.paradas ?? []).filter((p) => p.lat != null && p.lng != null).map((p, i) => ({
    id: p.id,
    lat: p.lat!,
    lng: p.lng!,
    rotulo: String(i + 1),
    titulo: p.nome,
    tom: p.visita_id && !p.em_andamento ? "feito" : undefined,
  }));
  const moverVisivel = r.editar && !!dia?.rota_id && (dia?.paradas.length ?? 0) > 1;

  return (
    <div className="cel-mg" data-testid="crm-roteiro">
      <section className="cel-cartao cel-mg-bloco cel-mg-filtros">
        <Field label="Vendedor">
          <SelectBusca value={r.vend} onChange={(e) => r.setVend(e.target.value)} options={vends.data ?? []} placeholder="Selecione o vendedor" aria-label="Vendedor do roteiro" data-testid="crm-vendedor" />
        </Field>
        <div className="crm-semana" role="group" aria-label="Semana">
          <button type="button" className="btn" onClick={() => r.setSemana(somaDias(r.semana, -7))} aria-label="Semana anterior" data-testid="crm-semana-anterior"><ArrowLeft className="ic" aria-hidden="true" /></button>
          <b className="num" data-testid="crm-semana-rotulo">{rot.data ? rotuloSemana(rot.data.de, rot.data.ate) : "…"}</b>
          <button type="button" className="btn" onClick={() => r.setSemana(somaDias(r.semana, 7))} aria-label="Próxima semana" data-testid="crm-semana-proxima"><ArrowRight className="ic" aria-hidden="true" /></button>
          <button type="button" className="btn" onClick={() => { r.setSemana(segundaDe(hojeISO())); r.setDiaSel(hojeISO()); }}>Hoje</button>
        </div>
        {r.editar && (
          <Button className="cel-bt largo" carregando={r.gerar.isPending} disabled={!r.vend} onClick={() => r.gerar.mutate()} data-testid="crm-gerar">
            <Sparkle className="ic" aria-hidden="true" />Gerar pela frequência
          </Button>
        )}
      </section>

      <ErroApoio consultas={[[vends, "os vendedores"], [cfg, "o mapa"]]} />

      {estadoDaLista(rot, false) === "erro" ? (
        <ErroCarregar q={rot} oque="o roteiro" />
      ) : rot.isLoading || !vends.data ? (
        <EsqueletoLista />
      ) : !rot.data ? (
        <Empty icon={<RouteIcon className="ic lg" />} title="Selecione um vendedor" text="O roteiro é gerado a partir da frequência de visita de cada cliente da carteira." />
      ) : (
        <>
          <div className="crm-dias" role="group" aria-label="Dias da semana">
            {dias.map((d) => (
              <button type="button" key={d.data} className={`crm-dia ${d.atrasadas > 0 ? "atras" : ""} ${d.total > 0 && d.feitas === d.total ? "fim" : ""}`} aria-pressed={d.data === diaAtivo} onClick={() => r.setDiaSel(d.data)} data-testid="crm-dia">
                <span>{diaSem(d.data)}</span><b className="num">{d.data.slice(8)}</b><small className="num">{d.total === 0 ? "—" : d.feitas > 0 ? `${d.feitas}/${d.total}` : String(d.total)}</small>
              </button>
            ))}
          </div>

          {dia && dia.atrasadas > 0 && (
            <div className="crm-aviso warn" role="status">
              <Warning className="ic" aria-hidden="true" />
              <span><b>{contagem(dia.atrasadas, "visita atrasada", "visitas atrasadas")}</b> de dias anteriores foram incluídas neste dia e ficam em vermelho até serem realizadas.</span>
            </div>
          )}

          <section className="cel-cartao cel-mg-bloco">
            <div className="cel-mg-bloco-cab">
              <h3>{dia ? diaLongo(dia.data) : ""}</h3>
              <small className="ent-sub">
                {dia && dia.total > 0 ? `${contagem(dia.total, "visita", "visitas")} · ${numeroAte(dia.km, 3)} km · ~${Math.floor(dia.minutos / 60)} h ${String(dia.minutos % 60).padStart(2, "0")}` : "sem visitas"}
              </small>
            </div>
            <div className="cel-mg-acoes">
              {dia?.rota_id && dia.total > 1 && (
                <Button className="cel-bt" carregando={r.otimizar.isPending} onClick={() => r.otimizar.mutate(dia.rota_id!)} data-testid="crm-otimizar">
                  <MapTrifold className="ic" aria-hidden="true" />Melhor ordem
                </Button>
              )}
              {dia && dia.data >= hojeISO() && (
                <Button type="button" className="cel-bt primary" onClick={() => r.setAdicionar(dia.data)} data-testid="crm-adicionar-visita">
                  <Plus className="ic" aria-hidden="true" />Adicionar visita
                </Button>
              )}
            </div>

            {!dia || dia.paradas.length === 0 ? (
              <Empty icon={<RouteIcon className="ic lg" />} title="Sem visitas neste dia" text={dia && dia.data >= hojeISO() ? "Gere o roteiro pela frequência ou adicione uma visita." : undefined} />
            ) : (
              <ListaOrdenavel
                itens={dia.paradas}
                id={(p: ParadaRoteiro) => p.cliente_id}
                nome={(p) => p.nome}
                travado={(p) => !!p.visita_id}
                testid="crm-lista"
                desabilitado={!r.editar || !dia.rota_id}
                onMudou={(ids) => dia.rota_id && r.ordenar.mutate({ rota: dia.rota_id, ids })}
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
                          {p.atrasada && !feita && <span className="crm-pill d">Atrasada {contagem(p.atraso_dias, "dia", "dias")}</span>}
                          {feita && <span className={`crm-pill ${p.resultado === "pedido" ? "ok" : ""}`}>{p.resultado === "pedido" ? "Vendeu" : "Não vendeu"}</span>}
                          {p.em_andamento && <span className="crm-pill w">Em andamento</span>}
                          {p.curta && <span className="crm-pill w">Visita curta</span>}
                          {p.frequencia && <span className="crm-pill">{capTexto(p.frequencia)}</span>}
                          {!feita && p.dias_sem_compra != null && p.dias_sem_compra >= 30 && <span className="crm-pill w">Sem compra há {contagem(p.dias_sem_compra, "dia", "dias")}</span>}
                        </span>
                      </span>
                      <div className="cel-mg-parada-ac">
                        {moverVisivel && !p.visita_id && (
                          <>
                            <button type="button" className="btn sm icon" aria-label={`Subir ${p.nome}`} disabled={!ctx.podeSubir} onClick={ctx.moverCima}><ArrowUp className="ic" aria-hidden="true" /></button>
                            <button type="button" className="btn sm icon" aria-label={`Descer ${p.nome}`} disabled={!ctx.podeDescer} onClick={ctx.moverBaixo}><ArrowDown className="ic" aria-hidden="true" /></button>
                          </>
                        )}
                        <button type="button" className="btn sm" onClick={() => r.setVer({ id: p.cliente_id, nome: p.nome })} aria-label={`Ver ${p.nome}`} data-testid="crm-ver-cliente">
                          <UserFocus className="ic" aria-hidden="true" />Ver
                        </button>
                      </div>
                    </li>
                  );
                }}
              />
            )}
            {!r.editar && <p className="crm-dica">Para alterar a ordem ou o dia, é necessária a permissão de editar rotas.</p>}
          </section>

          <section className="cel-cartao cel-mg-bloco">
            {!cfg.data ? (
              <Spinner />
            ) : pinos.length > 0 ? (
              <Mapa pinos={pinos} altura={240} tilesUrl={cfg.data.tiles_url} atribuicao={cfg.data.atribuicao} rotulo={`Mapa do roteiro de ${dia ? diaSem(dia.data) : ""}`} />
            ) : (
              <Empty title="Sem pontos no mapa" text="Os clientes do dia ainda não têm o ponto marcado no mapa." />
            )}
          </section>
        </>
      )}

      <Cliente360Sheet clienteId={r.ver?.id ?? null} nome={r.ver?.nome} onFechar={() => r.setVer(null)} />
      {r.editar && <AdicionarVisitaSheet data={r.adicionar} vendedorId={r.vend} onFechar={() => r.setAdicionar(null)} />}
    </div>
  );
}

function CoberturaCelular() {
  const c = useCoberturaGestor(() => undefined);
  const vends = useFuncionariosOpcoes();
  const res = usePositivacaoQuery(c.de, c.ate, c.sc, c.sv, c.vend);
  const lista = useNaoCobertosQuery(c.de, c.ate, c.sc, c.sv, c.vend, c.situacao, c.pag);
  const kpis = kpisCobertura(res.data?.equipe, c.sc, c.sv);
  const linhas = res.data?.vendedores ?? [];
  return (
    <div className="cel-mg" data-testid="crm-cobertura">
      <section className="cel-cartao cel-mg-bloco cel-mg-filtros">
        <div className="seg" role="group" aria-label="Período">
          {([["semana", "Semana"], ["30", "30 dias"], ["mes", "Mês"]] as const).map(([v, l]) => (
            <button type="button" key={v} aria-pressed={c.periodo === v} onClick={() => { c.setPeriodo(v); c.setPag(1); }} data-testid={`crm-periodo-${v}`}>{l}</button>
          ))}
        </div>
        <Field label="Vendedor"><SelectBusca value={c.vend} onChange={(e) => { c.setVend(e.target.value); c.setPag(1); }} options={vends.data ?? []} placeholder="Todos" aria-label="Vendedor" /></Field>
        <Field label="Sem compra há (dias)"><Input kind="inteiro" value={c.semCompra} onChange={(e) => { c.setSemCompra(digits(e.target.value)); c.setPag(1); }} aria-label="Dias sem compra" data-testid="crm-sem-compra" /></Field>
        <Field label="Sem visita há (dias)"><Input kind="inteiro" value={c.semVisita} onChange={(e) => { c.setSemVisita(digits(e.target.value)); c.setPag(1); }} aria-label="Dias sem visita" data-testid="crm-sem-visita" /></Field>
      </section>
      <ErroApoio consultas={[[vends, "os vendedores"]]} />
      <CorpoDaLista q={res} oque="a cobertura" carregando={<EsqueletoLista />}>
        {() => (
          <>
            <div className="cel-cartao cel-mg-stats">
              {kpis.map((k) => (
                <div className="cel-mg-stat" key={k.id}>
                  <span className="cel-mg-stat-l">{k.l}</span>
                  <strong className="cel-mg-stat-v" data-testid={`crm-kpi-${k.id}`}>{k.v}</strong>
                  <span className="cel-mg-stat-m">{k.id === "sem-compra" && (res.data?.equipe.visitas_curtas ?? 0) > 0 ? <b className="crm-alerta">{k.m}</b> : k.m}</span>
                  {k.w != null && <div className={`crm-barra ${k.t}`} aria-hidden="true"><i style={{ width: `${k.w}%` }} /></div>}
                </div>
              ))}
            </div>

            <Secao titulo="Por vendedor" resumo={`${fmtDiaISO(c.de)} a ${fmtDiaISO(c.ate)}`}>
              {linhas.length === 0 ? (
                <Empty title="Nenhuma carteira no período" text="Clientes entram na carteira de um vendedor no cadastro (campo Vendedor)." />
              ) : (
                <ul className="cel-cartao" data-testid="crm-vendedores">
                  {linhas.map((v) => (
                    <li key={v.vendedor.id} className="cel-mg-parada" data-testid="crm-vendedor-linha">
                      <div className="cel-mg-parada-t">
                        <b>{v.vendedor.nome}</b>
                        <small className="num">{contagem(v.carteira, "cliente", "clientes")}</small>
                      </div>
                      <small className="num">
                        Positivada: <b className={tomCobertura(v.positivados_pct)}>{v.positivados_pct}%</b> ({v.positivados}/{v.carteira}) · Visitada: <b className={tomCobertura(v.visitados_pct)}>{v.visitados_pct}%</b> ({v.visitados}/{v.carteira})
                      </small>
                      <small className="num">
                        Sem visita: {v.sem_visita} · Sem compra: {v.sem_compra} · Visitas curtas: {v.visitas_curtas > 0 ? <b className="crm-alerta">{v.visitas_curtas}</b> : 0}
                      </small>
                    </li>
                  ))}
                </ul>
              )}
            </Secao>

            <Secao titulo="Clientes sem cobertura" resumo={contagem(lista.data?.total ?? 0, "cliente", "clientes")}>
              <div className="cel-mg-filtros">
                <Select
                  value={c.situacao}
                  onChange={(e) => { c.setSituacao(e.target.value as typeof c.situacao); c.setPag(1); }}
                  options={[
                    { value: "sem_compra", label: `Sem compra há ${c.sc}+ dias (reativar)` },
                    { value: "sem_visita", label: `Sem visita há ${c.sv}+ dias` },
                    { value: "nao_cobertos", label: "Sem visita e sem compra no período" },
                  ]}
                  aria-label="Situação"
                  data-testid="crm-situacao"
                />
              </div>
              {estadoDaLista(lista, false) === "erro" ? (
                <ErroCarregar q={lista} oque="os clientes sem cobertura" />
              ) : !lista.data ? (
                <EsqueletoLista />
              ) : lista.data.items.length === 0 ? (
                <Empty title="Nenhum cliente nesta lista" text="Toda a carteira está coberta para o filtro selecionado." />
              ) : (
                <ul className="cel-cartao" data-testid="crm-nao-cobertos">
                  {lista.data.items.map((it) => (
                    <li key={it.cliente_id} className="cel-mg-parada">
                      <div className="cel-mg-parada-t">
                        <b>{it.nome}{it.frequencia ? ` · ${capTexto(it.frequencia)}` : ""}</b>
                        {c.can("rotas.editar") && (
                          <button type="button" className="btn sm" disabled={c.agendar.isPending} onClick={() => c.agendar.mutate(it)} data-testid="crm-agendar">Agendar</button>
                        )}
                      </div>
                      <small>{it.vendedor.nome}</small>
                      <small className="num">
                        Sem compra: {it.dias_sem_compra != null ? contagem(it.dias_sem_compra, "dia", "dias") : "nunca comprou"} · Sem visita: {it.dias_sem_visita != null ? contagem(it.dias_sem_visita, "dia", "dias") : "nunca visitado"}
                      </small>
                    </li>
                  ))}
                </ul>
              )}
              <Paginacao pagina={c.pag} total={lista.data?.total ?? 0} tamanho={10} paginar={c.setPag} />
              {c.can("rotas.editar") && <p className="crm-dica">«Agendar» inclui o cliente no roteiro do vendedor, no próximo dia útil, na melhor posição.</p>}
            </Secao>
          </>
        )}
      </CorpoDaLista>
    </div>
  );
}

function FrequenciasCelular() {
  const f = useFrequenciasGestor();
  const vends = useFuncionariosOpcoes();
  const lista = useFrequenciasQuery(f.vend, f.busca, f.sem, f.pag);
  return (
    <div className="cel-mg" data-testid="crm-frequencias">
      <section className="cel-cartao cel-mg-bloco cel-mg-filtros">
        <Field label="Vendedor"><SelectBusca value={f.vend} onChange={(e) => { f.setVend(e.target.value); f.setPag(1); }} options={vends.data ?? []} placeholder="Todos" aria-label="Vendedor" data-testid="crm-freq-vendedor" /></Field>
        <Field como="div" label="Buscar cliente"><ComMicrofone aoTexto={f.setQ}><Input value={f.q} onChange={(e) => f.setQ(e.target.value)} placeholder="Nome ou CPF/CNPJ" aria-label="Buscar cliente" /></ComMicrofone></Field>
        <label className="cel-mg-marca"><input type="checkbox" checked={f.sem} onChange={(e) => { f.setSem(e.target.checked); f.setPag(1); }} data-testid="crm-freq-sem" /><span>Só sem frequência</span></label>
        {f.editar && (
          <Button className="cel-bt largo" carregando={f.aplicar.isPending} disabled={!f.vend} onClick={() => f.aplicar.mutate()} data-testid="crm-aplicar-sugestoes">
            <Sparkle className="ic" aria-hidden="true" />Aplicar sugestões{f.vend ? "" : " (selecione o vendedor)"}
          </Button>
        )}
      </section>
      <ErroApoio consultas={[[vends, "os vendedores"]]} />
      {estadoDaLista(lista, false) === "erro" ? (
        <ErroCarregar q={lista} oque="as frequências" />
      ) : !lista.data ? (
        <EsqueletoLista />
      ) : lista.data.items.length === 0 ? (
        <Empty title="Nenhum cliente" text="Ajuste os filtros." />
      ) : (
        <ul className="cel-cartao" data-testid="crm-freq-tabela">
          {lista.data.items.map((c) => (
            <li key={c.cliente_id} className="cel-mg-parada cel-mg-filtros" data-testid="crm-freq-linha">
              <div className="cel-mg-parada-t">
                <b>{c.nome}</b>
              </div>
              <small>{[c.vendedor?.nome, c.bairro, c.cidade].filter(Boolean).join(" · ") || "—"} · Última compra: {fmtDiaISO(c.ultima_compra, "nunca")}</small>
              {c.sugerida && <small>Sugerida pelo histórico: {capTexto(c.sugerida)}</small>}
              <Field label="Frequência">
                <Select
                  value={c.frequencia}
                  disabled={!f.editar}
                  placeholder="Fora do roteiro"
                  options={FREQ_OPCOES}
                  aria-label={`Frequência de ${c.nome}`}
                  data-testid="crm-freq-select"
                  onChange={(e) => f.salvar.mutate({ id: c.cliente_id, frequencia: e.target.value as "semanal" | "quinzenal" | "mensal" | "", dia: c.dia_semana })}
                />
              </Field>
              <Field label="Dia">
                <Select
                  value={c.dia_semana ? String(c.dia_semana) : ""}
                  disabled={!f.editar || !c.frequencia}
                  placeholder="Qualquer"
                  options={DIAS_SEMANA_OPCOES}
                  aria-label={`Dia da visita de ${c.nome}`}
                  onChange={(e) => c.frequencia && f.salvar.mutate({ id: c.cliente_id, frequencia: c.frequencia as "semanal" | "quinzenal" | "mensal", dia: e.target.value ? Number(e.target.value) : null })}
                />
              </Field>
            </li>
          ))}
        </ul>
      )}
      <Paginacao pagina={f.pag} total={lista.data?.total ?? 0} tamanho={15} paginar={f.setPag} />
      <p className="crm-dica">Cliente sem frequência não entra no roteiro automático. A sugestão é calculada pelo intervalo médio entre as compras dos últimos 180 dias (até 10 dias: semanal; até 21: quinzenal; acima: mensal).</p>
    </div>
  );
}

export default function CrmCampoCelular() {
  const [aba, setAba] = useState<"roteiro" | "cobertura" | "metas" | "painel" | "mapa" | "oportunidades" | "execucao" | "frequencias" | "cadencias">(() =>
    typeof window !== "undefined" && new URLSearchParams(window.location.search).get("aba") === "cadencias" ? "cadencias" : "roteiro",
  );
  const itens = useMemo(
    () => [
      { value: "roteiro" as const, label: "Roteiro" },
      { value: "cobertura" as const, label: "Cobertura" },
      { value: "metas" as const, label: "Metas e ranking" },
      { value: "painel" as const, label: "Painel do dia" },
      { value: "mapa" as const, label: "Mapa da carteira" },
      { value: "oportunidades" as const, label: "Oportunidades" },
      { value: "execucao" as const, label: "Execução no ponto de venda" },
      { value: "frequencias" as const, label: "Frequências" },
      { value: "cadencias" as const, label: "Cadências" },
    ],
    [],
  );

  return (
    <div className="cel cel-mg" data-testid="crm-campo-celular">
      <div className="cel-mg-topo-linha">
        <h1>CRM de campo</h1>
      </div>
      <div className="cel-mg-abas">
        <Tabs items={itens} value={aba} onChange={setAba} />
      </div>
      {aba === "roteiro" ? (
        <RoteiroCelular />
      ) : aba === "cobertura" ? (
        <CoberturaCelular />
      ) : aba === "frequencias" ? (
        <FrequenciasCelular />
      ) : (
        <div className="cel-mg-subaba">
          {aba === "metas" ? (
            <MetasTab />
          ) : aba === "painel" ? (
            <PainelTab />
          ) : aba === "mapa" ? (
            <Suspense fallback={<EsqueletoLista />}><MapaCarteiraTab /></Suspense>
          ) : aba === "oportunidades" ? (
            <OportunidadesTab />
          ) : aba === "execucao" ? (
            <ExecucaoTab />
          ) : (
            <CadenciasTab />
          )}
        </div>
      )}
    </div>
  );
}
