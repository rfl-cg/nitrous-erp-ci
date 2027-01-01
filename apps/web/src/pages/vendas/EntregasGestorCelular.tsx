// CEL-07: visão de celular de Vendas › Entregas (`/vendas/entregas`), usando os moldes de `ui/celular/` (CEL-02)
// e os hooks compartilhados em `entregas-dados.ts`. Carrega em chunk separado: computador e tablet não baixam este arquivo.
import { ArrowDown, ArrowUp, CalendarBlank, Columns, Gear, MapTrifold, Plus, Printer, Rows, Truck } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { FUSO_BRASILIA, dataCurta, fmtDataHoraSeg } from "../../lib/datas";
import { imprimirDocumento } from "../../lib/documentos";
import { statusCarga, statusParada } from "../../lib/entregas-rotulos";
import { avisoPopupBloqueado, brl, contagem, plural } from "../../lib/format";
import { useImagemProtegida } from "../../lib/imagem";
import { linkWeb } from "../../lib/links";
import { ativosOuAtual, useFuncionarios } from "../../lib/listas-apoio";
import { numeroAte } from "../../lib/numeros";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroCarregar, ErroOpcoes, erroDoDetalhe } from "../../ui/ErroCarregar";
import { AvisoWarn, Button, Empty, ListaTruncada, Spinner } from "../../ui/ui";
import { EsqueletoLista } from "../../ui/celular/Estados";
import { Folha } from "../../ui/celular/Folha";
import { Linha, type Tom } from "../../ui/celular/Linha";
import { Secao } from "../../ui/celular/Secao";
import { MdfeDaCarga } from "../fiscal/Mdfe";
import { agruparVendasElegiveis, FORMA_RECEBIMENTO_TEXTO, horaEntregasGestor, useCargaAcoes, useCargaDetalheQuery, useContasBancariasQuery, useElegiveisGestorQuery, useEntregasConfigQuery, useEntregasGestorEstado, useEntregasListaQuery, useNovaCargaGestorEstado, useSalvarConfigEntregas, useSituacoesPedidoQuery, type CargaGestor, type OrdemVendasEntrega, type ParadaGestor, type VistaPrazoEntrega } from "./entregas-dados";
import { chegadaTexto, duracao, ErroMapaEntregas, useMapaEntregas } from "./rotaEntrega";
import "../../ui/celular/ficha.css";
import "../entregas-venda.css";
import "./entregas.css";
import "./entregas-gestor-celular.css";

const EntregasQuadro = lazy(() => import("./EntregasQuadro"));
const MontarCargasDia = lazy(() => import("./MontarCargasDia"));
const RotaCargaMapa = lazy(() => import("./RotaCargaMapa"));

const TOM_STATUS: Record<string, Tom> = { "s-ok": "sucesso", "s-wait": "aviso", "s-err": "perigo", "s-info": "info", "s-off": "neutro" };

export default function EntregasGestorCelular() {
  const g = useEntregasGestorEstado();
  const lista = useEntregasListaQuery(g.dia);
  const r = lista.data?.resumo;
  const cargas = lista.data?.items ?? [];

  return (
    <div className="cel cel-mg" data-testid="entregas-gestor-celular">
      <div className="cel-mg-topo">
        <div className="cel-mg-topo-linha">
          <h1>Entregas</h1>
          <div className="seg visao" role="group" aria-label="Visão">
            <button type="button" aria-label="Lista" aria-pressed={g.visao === "lista"} onClick={() => g.setVisao("lista")} data-testid="visao-lista">
              <Rows className="ic" aria-hidden="true" />
            </button>
            <button type="button" aria-label="Quadro" aria-pressed={g.visao === "quadro"} onClick={() => g.setVisao("quadro")} data-testid="visao-quadro">
              <Columns className="ic" aria-hidden="true" />
            </button>
          </div>
        </div>
        <label className="cel-mg-data">
          <CalendarBlank className="ic" aria-hidden="true" />
          <input type="date" value={g.dia} onChange={(e) => g.setDia(e.target.value)} aria-label="Dia das entregas" data-testid="entregas-dia" />
        </label>
        <div className="cel-mg-acoes">
          {g.can("vendas.entregas.criar") && (
            <Button type="button" className="cel-bt primary" onClick={() => g.setNova(true)} data-testid="entregas-nova-carga">
              <Plus className="ic" aria-hidden="true" />Nova carga
            </Button>
          )}
          <Link to="/vendas/entregas/acompanhamento" className="btn cel-bt" data-testid="entregas-acompanhar">
            <Truck className="ic" aria-hidden="true" />Acompanhar o dia
          </Link>
          {g.can("vendas.entregas.criar") && (
            <Button type="button" className="cel-bt" onClick={() => g.setMontarDia(true)} data-testid="entregas-montar-dia">
              <Truck className="ic" aria-hidden="true" />Montar cargas do dia
            </Button>
          )}
          {g.can("vendas.auxiliares.editar") && (
            <Button type="button" className="cel-bt" onClick={() => g.setConfig(true)} data-testid="entregas-configurar">
              <Gear className="ic" aria-hidden="true" />Configurar
            </Button>
          )}
        </div>
      </div>

      <div className="cel-cartao cel-mg-stats" data-testid="entregas-resumo">
        {[
          ["Cargas em rota", String(r?.cargas_na_rua ?? 0)],
          ["Paradas realizadas", `${r?.paradas_feitas ?? 0} de ${r?.paradas_total ?? 0}`],
          ["Recebido na entrega", brl(r?.recebido ?? 0)],
          ["Retornaram", String(r?.voltaram ?? 0)],
        ].map(([l, v]) => (
          <div className="cel-mg-stat" key={l}>
            <span className="cel-mg-stat-l">{l}</span>
            <strong className="cel-mg-stat-v">{v}</strong>
          </div>
        ))}
      </div>

      {lista.isLoading ? (
        <EsqueletoLista />
      ) : lista.isError ? (
        <ErroCarregar q={lista} oque="as entregas" />
      ) : cargas.length === 0 ? (
        <Empty icon={<Truck />} title="Nenhuma carga neste dia" text={g.can("vendas.entregas.criar") ? "Monte uma carga com as vendas faturadas que ainda não foram entregues." : "As cargas montadas aparecem aqui."} />
      ) : g.visao === "quadro" ? (
        <Suspense fallback={<EsqueletoLista />}>
          <EntregasQuadro cargas={cargas} aoAbrirCarga={g.setAberta} />
        </Suspense>
      ) : (
        <Secao titulo="Cargas do dia" resumo={contagem(cargas.length, "carga", "cargas")}>
          <ul className="cel-cartao cel-mg-cargas" aria-label="Entregas" data-testid="entregas-lista">
            {cargas.map((c) => {
              const [t, cls] = statusCarga(c.status);
              const saida = horaEntregasGestor(c.saiu_em);
              const feitas = c.entregues + c.nao_entregues;
              const sec = [
                `${feitas} de ${contagem(c.paradas, "parada", "paradas")}`,
                c.nao_entregues ? contagem(c.nao_entregues, "retornou", "retornaram") : "",
                saida ? `saída ${saida}` : "",
              ].filter(Boolean).join(" · ");
              return (
                <Linha
                  key={c.id}
                  titulo={`Carga nº ${c.numero} · ${c.entregador_nome}`}
                  secundaria={<>{sec}<span className="cel-mg-valores">A receber {brl(c.a_receber)} · Recebido {brl(c.recebido)}</span></>}
                  situacao={{ texto: t, tom: TOM_STATUS[cls] ?? "neutro" }}
                  aoTocar={() => g.setAberta(c.id)}
                  abreDialogo
                  seta
                  testid="entrega-linha"
                />
              );
            })}
          </ul>
        </Secao>
      )}

      <CargaFolha id={g.aberta} onFechar={() => g.setAberta(null)} />
      {g.nova && (
        <NovaCargaGestorFolha
          onFechar={() => g.setNova(false)}
          onCriada={(id) => {
            g.setNova(false);
            g.invalidar();
            g.setAberta(id);
          }}
        />
      )}
      {g.montarDia && (
        <Suspense fallback={null}>
          <MontarCargasDia
            onFechar={() => g.setMontarDia(false)}
            onCriadas={() => {
              g.setMontarDia(false);
              g.invalidar();
            }}
          />
        </Suspense>
      )}
      {g.config && <ConfigurarFolha onFechar={() => g.setConfig(false)} />}
    </div>
  );
}

function CargaFolha({ id, onFechar }: { id: string | null; onFechar: () => void }) {
  const q = useCargaDetalheQuery(id);
  const c = q.data;
  const d = useCargaAcoes(id, c);
  // erro-silencioso: falha do mapa aparece em <ErroMapaEntregas mapa={mapa} />
  const mapa = useMapaEntregas(!!c?.rota);

  return (
    <>
      <Folha aberta={!!id} onFechar={onFechar} titulo={c ? `Carga nº ${c.numero}` : "Carga de entrega"}>
        <div className="cel-mg" data-testid="entrega-detalhe">
          {erroDoDetalhe(q) ? (
            <ErroCarregar q={q} oque="a carga" />
          ) : !c ? (
            <EsqueletoLista />
          ) : (
            <>
              <dl className="cel-cartao cel-dados">
                <div><dt>Entregador</dt><dd>{c.entregador_nome}</dd></div>
                <div><dt>Situação</dt><dd data-tom={TOM_STATUS[statusCarga(c.status)[1]]}>{statusCarga(c.status)[0]}</dd></div>
                <div><dt>Paradas</dt><dd>{contagem(c.entregues, "entregue", "entregues")} · {contagem(c.nao_entregues, "retornou", "retornaram")}</dd></div>
                <div><dt>A receber</dt><dd>{brl(c.a_receber)}</dd></div>
                <div><dt>Recebido</dt><dd>{brl(c.recebido)}</dd></div>
              </dl>

              {c.paradas.some((p) => p.pendencia) && (
                <AvisoWarn className="ent-aviso-topo">
                  {contagem(c.paradas.filter((p) => p.pendencia).length, "parada com pendência", "paradas com pendência")}: confira abaixo.
                </AvisoWarn>
              )}

              <MdfeDaCarga cargaId={c.id} status={c.status} />

              {d.aberta && d.podeRota && d.emAberto > 0 && (
                <div className="cel-mg-acoes">
                  <Button type="button" className="cel-bt" carregando={d.otimizar.isPending} onClick={() => d.otimizar.mutate(c.id)} disabled={d.otimizar.isPending} data-testid="entrega-otimizar">
                    <MapTrifold className="ic" aria-hidden="true" />{d.otimizar.isPending ? "Calculando a rota…" : c.rota ? "Reotimizar a rota" : "Otimizar a rota"}
                  </Button>
                </div>
              )}

              {c.status !== "cancelada" && c.paradas.some((p) => p.itens.length > 0) && (
                <div className="cel-mg-acoes">
                  <Button type="button" className="cel-bt" onClick={() => imprimirDocumento(`/imprimir/separacao?id=${c.id}&formato=a4`, undefined, avisoPopupBloqueado(d.toast))} data-testid="entrega-lista-separacao">
                    <Printer className="ic" aria-hidden="true" />Lista de separação
                  </Button>
                  <Button type="button" className="cel-bt" onClick={() => imprimirDocumento(`/imprimir/separacao?id=${c.id}&formato=termico`, undefined, avisoPopupBloqueado(d.toast))} data-testid="entrega-lista-termica">
                    Térmica 80 mm
                  </Button>
                </div>
              )}

              {c.rota && (
                <div className="ent-rota-res" data-testid="entrega-rota-resumo">
                  {c.rota.km != null ? (
                    <p>
                      <b className="num">{numeroAte(c.rota.km, 3)} km</b> · <b className="num">{duracao(c.rota.minutos ?? 0)}</b> de direção · {c.rota.provedor !== "proximidade" ? "pelas ruas" : "estimativa em linha reta"}
                      {c.rota.origem_lat == null ? " · a loja não tem endereço no cadastro: a rota parte da primeira parada" : ""}
                    </p>
                  ) : (
                    <p>A ordem foi alterada manualmente. Reotimize para ver km e horários de chegada.</p>
                  )}
                  {c.rota.sem_ponto > 0 && (
                    <AvisoWarn>
                      {contagem(c.rota.sem_ponto, "parada não foi localizada", "paradas não foram localizadas")} no mapa (sem endereço ou endereço desconhecido). {plural(c.rota.sem_ponto, "Permanece", "Permanecem")} no fim da rota.
                    </AvisoWarn>
                  )}
                </div>
              )}
              {c.rota && <ErroMapaEntregas mapa={mapa} />}
              {c.rota && mapa.data && (
                <Suspense fallback={<Spinner />}>
                  <RotaCargaMapa carga={c} tilesUrl={mapa.data.tiles_url} pmtilesUrl={mapa.data.pmtiles_url} atribuicao={mapa.data.atribuicao} altura={220} />
                </Suspense>
              )}

              <Secao titulo="Paradas" resumo={contagem(c.paradas.length, "parada", "paradas")}>
                <ol className="cel-cartao">
                  {c.paradas.map((p, n) => {
                    const [t, cls] = statusParada(p.status);
                    return (
                      <li key={p.id} className="cel-mg-parada" data-testid="entrega-parada" data-status={p.status}>
                        <div className="cel-mg-parada-t">
                          <b>{n + 1}. {p.cliente_nome}</b>
                          <span className={`status ${cls}`}>{t}{p.status === "entregue" ? ` ${horaEntregasGestor(p.concluida_em)}` : ""}</span>
                        </div>
                        <small>Venda nº {p.numero_venda} · {p.endereco || "sem endereço"}</small>
                        {p.eta_min != null && p.status !== "entregue" && p.status !== "nao_entregue" && (
                          <small className="ent-eta" data-testid="entrega-eta">
                            {chegadaTexto(c.saiu_em, p.eta_min)}{p.trecho_km != null && p.trecho_km > 0 ? ` · ${numeroAte(p.trecho_km, 3)} km do ponto anterior` : ""}
                          </small>
                        )}
                        <small>
                          {Number(p.a_receber) > 0 ? `Receber ${brl(p.a_receber)}` : "Sem valor a receber"}
                          {p.status === "entregue" && p.forma_recebimento ? ` · ${FORMA_RECEBIMENTO_TEXTO[p.forma_recebimento]} ${brl(p.valor_recebido)}` : ""}
                          {p.status === "nao_entregue" || p.status === "adiada" ? ` · ${p.motivo}` : ""}
                        </small>
                        {p.pendencia && (
                          <AvisoWarn role="alert" data-testid="entrega-pendencia">
                            {p.pendencia}
                            {Number(p.valor_recebido) > 0 && p.forma_recebimento && p.forma_recebimento !== "nao_recebi" ? ` Valor recebido na entrega: ${brl(p.valor_recebido)} (${FORMA_RECEBIMENTO_TEXTO[p.forma_recebimento]}).` : ""}
                          </AvisoWarn>
                        )}
                        <div className="cel-mg-parada-ac">
                          {(p.tem_foto || p.tem_assinatura) && (
                            <button type="button" className="btn sm" onClick={() => d.setProva(p)} data-testid="entrega-ver-prova">Ver a prova</button>
                          )}
                          {p.status === "entregue" && !p.situacao_ok && d.can("vendas.entregas.editar") && (
                            <button type="button" className="btn sm" onClick={() => d.reprocessar(p)}>Ajustar a situação</button>
                          )}
                          {(p.status === "entregue" || p.status === "nao_entregue") && d.can("vendas.entregas.excluir") && (
                            <button type="button" className="btn sm" onClick={() => void d.desfazer(p)} data-testid="entrega-desfazer">Desfazer</button>
                          )}
                          {d.aberta && p.status !== "entregue" && p.status !== "nao_entregue" && d.podeRota && (
                            <>
                              <button type="button" className="btn sm icon" aria-label="Subir na rota" disabled={n === 0} onClick={() => d.mover(p, -1)}><ArrowUp className="ic" aria-hidden="true" /></button>
                              <button type="button" className="btn sm icon" aria-label="Descer na rota" disabled={n === c.paradas.length - 1} onClick={() => d.mover(p, 1)}><ArrowDown className="ic" aria-hidden="true" /></button>
                            </>
                          )}
                          {p.navegar_url && <a className="btn sm" href={linkWeb(p.navegar_url)} target="_blank" rel="noreferrer">Mapa</a>}
                        </div>
                      </li>
                    );
                  })}
                </ol>
              </Secao>

              {d.aberta && d.can("vendas.entregas.excluir") && c.entregues === 0 && (
                <Button type="button" className="cel-bt largo" onClick={() => void d.cancelar()} data-testid="entrega-cancelar">Cancelar a carga</Button>
              )}
            </>
          )}
        </div>
      </Folha>
      {d.prova && c && <ProvaFolha carga={c} parada={d.prova} onFechar={() => d.setProva(null)} />}
      {d.confirmNode}
    </>
  );
}

function ProvaFolha({ carga, parada, onFechar }: { carga: CargaGestor; parada: ParadaGestor; onFechar: () => void }) {
  const base = `/v1/entregas/${carga.id}/paradas/${parada.id}`;
  const foto = useImagemProtegida(parada.tem_foto ? `${base}/foto` : null).url;
  const ass = useImagemProtegida(parada.tem_assinatura ? `${base}/assinatura` : null).url;
  return (
    <Folha aberta onFechar={onFechar} titulo={`Prova · ${parada.cliente_nome}`}>
      <div className="ent-prova-g" data-testid="entrega-prova">
        <p className="ent-sub">
          {parada.concluida_em ? fmtDataHoraSeg(parada.concluida_em, FUSO_BRASILIA) : ""}
          {parada.distancia_m != null ? ` · a ${Math.round(parada.distancia_m)} m da porta` : parada.lat != null ? " · com a localização do aparelho" : " · sem localização"}
        </p>
        <p>
          Recebeu: <b>{parada.recebeu_nome || "—"}</b>
          {parada.forma_recebimento ? ` · pagamento: ${FORMA_RECEBIMENTO_TEXTO[parada.forma_recebimento]}, ${brl(parada.valor_recebido)}` : ""}
        </p>
        {parada.tem_foto && (foto ? <img src={foto} alt="Foto da entrega" className="ent-prova-img" /> : <Spinner />)}
        {parada.tem_assinatura && (ass ? <img src={ass} alt="Assinatura de quem recebeu" className="ent-prova-ass" /> : <Spinner />)}
      </div>
    </Folha>
  );
}

function NovaCargaGestorFolha({ onFechar, onCriada }: { onFechar: () => void; onCriada: (id: string) => void }) {
  const n = useNovaCargaGestorEstado(onCriada);
  const lista = useElegiveisGestorQuery(n.filtro);
  const funcs = useFuncionarios();
  const cfg = useEntregasConfigQuery();
  const comCaixa = new Set((cfg.data?.entregadores ?? []).map((x) => x.funcionario_id));
  const itens = lista.data?.items ?? [];
  const prazos = lista.data?.prazos;
  const entregadores = ativosOuAtual(funcs.data?.items, n.entregador);
  const grupos = agruparVendasElegiveis(itens, n.ordem);
  const chips: [VistaPrazoEntrega, string, number | undefined][] = [
    ["hoje", "Hoje e atrasadas", prazos ? prazos.hoje + prazos.atrasadas : undefined],
    ["proximas", "Próximos dias", prazos?.futuras],
    ["sem", "Sem data", prazos?.sem_prazo],
    ["todas", "Todas", prazos ? prazos.hoje + prazos.atrasadas + prazos.futuras + prazos.sem_prazo : undefined],
  ];
  return (
    <Folha
      aberta
      onFechar={onFechar}
      titulo="Nova carga de entrega"
      rodape={
        <div className="cel-mg-rodape">
          <Button type="button" className="cel-bt" onClick={onFechar}>Cancelar</Button>
          <Button type="button" className="cel-bt primary" carregando={n.salvando} disabled={!n.marcadas.length || !n.entregador || n.salvando} onClick={() => void n.criar()} data-testid="entregas-montar">
            Montar a carga{n.marcadas.length ? ` (${n.marcadas.length})` : ""}
          </Button>
        </div>
      }
    >
      <div className="cel-mg-filtros">
        <label className="f">
          <span>Entregador</span>
          <select value={n.entregador} onChange={(e) => n.setEntregador(e.target.value)} data-testid="entregas-entregador">
            <option value="">Selecione…</option>
            {entregadores.map((f) => <option key={f.id} value={f.id}>{f.nome}{comCaixa.has(f.id) ? "" : " (sem caixa)"}</option>)}
          </select>
        </label>
        <ErroOpcoes q={funcs} oque="os entregadores" />
        <ErroOpcoes q={cfg} oque="os caixas dos entregadores" />
        <label className="f">
          <span>Observação (opcional)</span>
          <input value={n.obs} onChange={(e) => n.setObs(e.target.value)} maxLength={500} />
        </label>

        <div className="ent-filtros" data-testid="entregas-filtros">
          <div className="ent-chips" role="group" aria-label="Prazo de entrega">
            {chips.map(([k, l, qtd]) => (
              <button key={k} type="button" className="ent-chip" aria-pressed={n.vista === k} onClick={() => n.setVista(k)} data-testid={`entregas-prazo-${k}`}>
                {l}{qtd != null ? <span className="num"> {qtd}</span> : null}
              </button>
            ))}
            <button type="button" className="ent-chip" aria-pressed={n.vista === "intervalo"} onClick={() => n.setVista("intervalo")} data-testid="entregas-prazo-intervalo">
              <CalendarBlank className="ic" aria-hidden="true" />Datas
            </button>
          </div>
          {n.vista === "intervalo" && (
            <div className="ent-datas">
              <label className="f"><span>De</span><input type="date" value={n.de} max={n.ate || undefined} onChange={(e) => n.setDe(e.target.value)} data-testid="entregas-prazo-de" /></label>
              <label className="f"><span>Até</span><input type="date" value={n.ate} min={n.de || undefined} onChange={(e) => n.setAte(e.target.value)} data-testid="entregas-prazo-ate" /></label>
            </div>
          )}
          <label className="f">
            <span>Agrupar por</span>
            <select value={n.ordem} onChange={(e) => n.setOrdem(e.target.value as OrdemVendasEntrega)} data-testid="entregas-ordem">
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
          vazio={
            itens.length === 0 ? (
              <Empty
                title={n.vista === "hoje" ? "Nenhuma venda com entrega para hoje" : "Nenhuma venda para entregar"}
                text={n.vista === "hoje" && prazos && prazos.futuras + prazos.sem_prazo > 0 ? `Há ${prazos.futuras} para os próximos dias e ${prazos.sem_prazo} sem data. Altere o filtro acima para vê-las.` : "As vendas faturadas que ainda não foram entregues aparecem aqui."}
              />
            ) : null
          }
        >
          <>
            <div className="cel-mg-barra">
              <button type="button" className="btn sm" onClick={() => n.alternarGrupo(itens, true)} data-testid="entregas-selecionar-todas">Selecionar as {itens.length} listadas</button>
              {n.marcadas.length > 0 && <button type="button" className="btn sm ghost" onClick={() => n.setEscolhidas({})}>Limpar ({n.marcadas.length})</button>}
            </div>
            {(lista.data?.total ?? 0) > itens.length && <ListaTruncada teto={itens.length} total={lista.data?.total} dica="refine pelo prazo" />}
            {grupos.map((g) => {
              const todas = g.vendas.every((v) => n.escolhidas[v.pedido_id]);
              const algumas = g.vendas.some((v) => n.escolhidas[v.pedido_id]);
              return (
                <div key={g.chave || "todas"} className="cel-cartao" data-testid="entregas-grupo">
                  {g.titulo && (
                    <div className="cel-mg-grupo-cab">
                      <label>
                        <input
                          type="checkbox"
                          checked={todas}
                          ref={(el) => { if (el) el.indeterminate = algumas && !todas; }}
                          onChange={(e) => n.alternarGrupo(g.vendas, e.target.checked)}
                          aria-label={`Selecionar todas as vendas de ${g.titulo}`}
                          data-testid="entregas-grupo-todas"
                        />
                        <span>{g.titulo}</span>
                        <small className="ent-sub">{contagem(g.vendas.length, "venda", "vendas")}</small>
                      </label>
                    </div>
                  )}
                  <ul className="cel-lista">
                    {g.vendas.map((v) => {
                      const on = !!n.escolhidas[v.pedido_id];
                      return (
                        <li key={v.pedido_id} className="cel-mg-parada">
                          <label className="cel-ent-venda-check">
                            <input type="checkbox" checked={on} onChange={(e) => n.alternar(v, e.target.checked)} aria-label={`Selecionar a venda ${v.numero_venda}`} data-testid="entregas-venda" />
                            <span className="cel-ent-venda-tx">
                              <b>nº {v.numero_venda} · {v.cliente_nome}</b>
                              <small>
                                {[v.bairro, v.cidade].filter(Boolean).join(" · ")}
                                {v.prazo_entrega ? ` · prazo ${dataCurta(v.prazo_entrega)}` : " · sem data"}
                                {v.atrasada && <span className="status s-wait ent-atraso"> atrasada</span>}
                              </small>
                              <small>{v.pagamento || "Sem parcela em aberto"}</small>
                            </span>
                            <b className="cel-ent-venda-val">{brl(v.total)}</b>
                          </label>
                          {(Number(v.a_receber_sugerido) > 0 || v.pagamento) && (
                            <label className="ent-receber">
                              <input type="checkbox" checked={n.receber[v.pedido_id] ?? Number(v.a_receber_sugerido) > 0} disabled={!v.pagamento} onChange={(e) => n.setReceber({ ...n.receber, [v.pedido_id]: e.target.checked })} />
                              Receber na entrega
                            </label>
                          )}
                        </li>
                      );
                    })}
                  </ul>
                </div>
              );
            })}
          </>
        </CorpoDaLista>
      </div>
    </Folha>
  );
}

function ConfigurarFolha({ onFechar }: { onFechar: () => void }) {
  const cfg = useEntregasConfigQuery();
  const sits = useSituacoesPedidoQuery();
  const funcs = useFuncionarios();
  const contas = useContasBancariasQuery();
  const [situacao, setSituacao] = useState<string | null>(null);
  const [caixas, setCaixas] = useState<Record<string, string> | null>(null);
  const atualSit = situacao ?? cfg.data?.situacao_entregue_id ?? "";
  const atualCaixas = caixas ?? Object.fromEntries((cfg.data?.entregadores ?? []).map((x) => [x.funcionario_id, x.conta_id]));
  const salvar = useSalvarConfigEntregas(atualSit, atualCaixas, onFechar);
  const contasLista = (contas.data as { items?: Array<{ id: string; nome: string }> } | undefined)?.items ?? [];
  const entregadores = ativosOuAtual(funcs.data?.items, (cfg.data?.entregadores ?? []).map((x) => x.funcionario_id));
  return (
    <Folha
      aberta
      onFechar={onFechar}
      titulo="Configurar as entregas"
      rodape={
        <div className="cel-mg-rodape">
          <Button type="button" className="cel-bt" onClick={onFechar}>Cancelar</Button>
          <Button type="button" className="cel-bt primary" carregando={salvar.isPending} onClick={() => salvar.mutate()} disabled={salvar.isPending || cfg.isLoading || erroDoDetalhe(cfg)} data-testid="entregas-config-salvar">Salvar</Button>
        </div>
      }
    >
      {erroDoDetalhe(cfg) ? (
        <ErroCarregar q={cfg} oque="a configuração das entregas" />
      ) : (
        <div className="cel-mg-filtros">
          <label className="f">
            <span>Situação da venda ao ser entregue</span>
            <select value={atualSit} onChange={(e) => setSituacao(e.target.value)} data-testid="entregas-config-situacao">
              <option value="">Não alterar a situação</option>
              {(sits.data ?? []).filter((s) => s.etapa === "venda").map((s) => <option key={s.id} value={s.id}>{s.nome}</option>)}
            </select>
            <small className="ent-sub">As automações da situação (estoque, financeiro, nota, mensagem) são executadas como em qualquer alteração.</small>
          </label>
          <ErroOpcoes q={sits} oque="as situações" />
          <Secao titulo="Caixa de cada entregador">
            <p className="ent-sub">A conta que recebe o dinheiro e o Pix da entrega. Sem caixa, a carga não pode cobrar na entrega.</p>
            <ErroOpcoes q={funcs} oque="os entregadores" />
            <ErroOpcoes q={contas} oque="as contas bancárias" />
            <div className="cel-mg-filtros">
              {entregadores.map((f) => (
                <label key={f.id} className="f">
                  <span>{f.nome}</span>
                  <select value={atualCaixas[f.id] ?? ""} onChange={(e) => setCaixas({ ...atualCaixas, [f.id]: e.target.value })} data-testid="entregas-config-caixa">
                    <option value="">Sem caixa</option>
                    {contasLista.map((ct) => <option key={ct.id} value={ct.id}>{ct.nome}</option>)}
                  </select>
                </label>
              ))}
            </div>
          </Secao>
        </div>
      )}
    </Folha>
  );
}
