// Revisão e fechamento de contagem no celular (CEL-12): resumo KPIs, pendências de aprovação, rodada cíclica,
// itens em LinhaProduto (Contado / Sistema / Divergência), recontagem, aprovação individual/total, fechar, cancelar e desfazer.
import { ArrowsLeftRight, Barcode, CheckCircle, ClockCounterClockwise, ShieldCheck, Warning, XCircle } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { msgErroSimples } from "../../../lib/erro";
import { brl, dataHoraBR } from "../../../lib/format";
import { qtd } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useCan } from "../../../lib/session";
import { Ficha } from "../../../ui/celular/Ficha";
import { type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Secao } from "../../../ui/celular/Secao";
import { juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Button, useConfirm, useToast } from "../../../ui/ui";
import { EstadoSemConexao, useRolarAoTopo } from "./comum-celular";
import "./estoque-celular.css";
import type { Schemas } from "@nitrous/api-client";

type Item = Schemas["ContagemItem"];

const STATUS: Record<string, { l: string; c: string }> = {
  aberta: { l: "Aberta", c: "s-wait" },
  fechada: { l: "Fechada", c: "s-ok" },
  desfeita: { l: "Desfeita", c: "s-draft" },
  cancelada: { l: "Cancelada", c: "s-cancel" },
};
const SITUACAO: Record<string, { l: string; c: string }> = {
  bateu: { l: "Conferido", c: "s-draft" },
  diferenca: { l: "Diferença", c: "s-wait" },
  aprovar: { l: "Precisa aprovar", c: "s-cancel" },
  ajustada: { l: "Ajustada", c: "s-ok" },
  desfeita: { l: "Desfeita", c: "s-draft" },
};
const MOTIVO_CICLICA: Record<string, string> = { saldo_negativo: "Saldo negativo", divergencia: "Divergiu na última contagem", curva: "Curva ABC" };

const sinal = (v: string) => (Number(v) > 0 ? `+${qtd(v)}` : Number(v) < 0 ? `−${qtd(v.replace("-", ""))}` : "0");
const reais = (v: string) => (v === "" || Number(v) === 0 ? "—" : `${Number(v) > 0 ? "+" : "−"}${brl(Math.abs(Number(v)))}`);
const nomeItem = (i: Pick<Item, "nome" | "variacao">) => (i.variacao ? `${i.nome} · ${i.variacao}` : i.nome);

export default function ContagemVerCelular({ id }: { id: string }) {
  useRolarAoTopo();
  const can = useCan();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node: confirmNode } = useConfirm();
  const [soDif, setSoDif] = useState(false);
  const [ocupado, setOcupado] = useState("");

  const q = useQuery({
    queryKey: ["contagem", id],
    queryFn: () => api.call(api.client.GET("/contagens/{id}", { params: { path: { id } } })),
    refetchInterval: (c) => (c.state.data?.status === "aberta" ? 10_000 : false),
  });
  const c = q.data?.id === id ? q.data : undefined;
  const semRede = !c && (q.isPaused || (q.isError && ehErroDeRede(q.error)));

  const recarregar = () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: ["contagem", id] }),
      qc.invalidateQueries({ queryKey: ["contagens"] }),
      qc.invalidateQueries({ queryKey: ["contagens-cel"] }),
      qc.invalidateQueries({ queryKey: ["contagem-ciclica"] }),
      qc.invalidateQueries({ queryKey: ["movimentacoes"] }),
      qc.invalidateQueries({ queryKey: ["movimentacoes-estoque-cel"] }),
      qc.invalidateQueries({ queryKey: ["posicao"] }),
    ]);

  const fazer = async (chave: string, fn: () => Promise<unknown>, ok: string) => {
    setOcupado(chave);
    try {
      await fn();
      await recarregar();
      toast(ok);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível concluir agora."), "erro");
    } finally {
      setOcupado("");
    }
  };

  if (semRede) {
    return (
      <div className="est-cel">
        <Ficha nome={`contagem:${id}`} titulo="Contagem" aoVoltar={() => void nav({ to: "/estoque/contagens" })}>
          <EstadoSemConexao aoTentar={() => void q.refetch()} />
        </Ficha>
      </div>
    );
  }

  const aberta = c?.status === "aberta";
  const fechada = c?.status === "fechada";
  const gerir = can("estoque.contagens.gerir");
  const contar = can("estoque.contagens.contar");
  const aprovar = can("estoque.contagens.aprovar");
  const verCustos = can("relatorios.custos.ver");

  const lista = (c?.itens ?? []).filter((i) => !soDif || (i.situacao !== "bateu" && Number(i.ajuste || 0) !== 0));
  const aAjustar = (c?.itens ?? []).filter((i) => Number(i.ajuste || 0) !== 0 && i.contado !== "").length;
  const sobra = (c?.itens ?? []).filter((i) => Number(i.valor || 0) > 0).reduce((t, i) => t + Number(i.valor), 0);
  const perda = (c?.itens ?? []).filter((i) => Number(i.valor || 0) < 0).reduce((t, i) => t + Number(i.valor), 0);

  const fechar = async (aprovando: boolean) => {
    if (!c) return;
    const ok = await confirm(
      "Fechar a contagem?",
      `${aAjustar === 0 ? "Nenhum produto com divergência: o estoque não é alterado." : `${aAjustar} ${aAjustar === 1 ? "produto será ajustado" : "produtos serão ajustados"} no estoque${verCustos ? ` (sobra ${brl(sobra)}, perda ${brl(Math.abs(perda))})` : ""}.`}${aprovando ? ` Você aprova também a divergência significativa de ${c.pendentes_aprovacao} ${c.pendentes_aprovacao === 1 ? "produto" : "produtos"}.` : ""} As vendas posteriores à leitura são descontadas da divergência. É possível desfazer em até 24 h.`,
      "Fechar contagem",
    );
    if (ok) {
      await fazer("fechar", () => api.call(api.client.POST("/contagens/{id}/fechar", { params: { path: { id } }, body: { aprovar_divergencias: aprovando } })), "Contagem fechada");
    }
  };
  const desfazer = async () => {
    const ok = await confirm(
      "Desfazer a contagem?",
      "Os ajustes são estornados: o saldo de cada produto retorna ao anterior à contagem, sem desfazer as vendas posteriores. O registro fica em Movimentações.",
      "Desfazer contagem",
      true,
    );
    if (ok) await fazer("desfazer", () => api.call(api.client.POST("/contagens/{id}/desfazer", { params: { path: { id } } })), "Contagem desfeita");
  };
  const cancelar = async () => {
    const ok = await confirm("Cancelar a contagem?", "Nada é lançado no estoque e as leituras permanecem apenas como histórico.", "Cancelar contagem", true);
    if (ok) await fazer("cancelar", () => api.call(api.client.POST("/contagens/{id}/cancelar", { params: { path: { id } } })), "Contagem cancelada");
  };

  const outrasAcoes: AcaoDaFolha[] = [
    ...(aberta && contar ? [{ rotulo: "Contar agora", icone: Barcode, aoTocar: () => void nav({ to: "/campo/contagem" }) }] : []),
    ...(aberta && gerir ? [{ rotulo: "Cancelar contagem", icone: XCircle, perigo: true, aoTocar: () => void cancelar() }] : []),
    { rotulo: "Ver movimentações", icone: ArrowsLeftRight, aoTocar: () => void nav({ to: "/estoque/movimentacoes" }) },
  ];

  const acaoPrincipal = () => {
    if (!c) return undefined;
    if (aberta && gerir) {
      return {
        rotulo: "Fechar contagem",
        icone: CheckCircle,
        rotuloCarregando: "Fechando…",
        carregando: ocupado === "fechar",
        desabilitado: !!ocupado || c.pendentes_aprovacao > 0 || c.itens.length === 0,
        aoTocar: () => fechar(false),
        testid: "contagem-fechar",
      };
    }
    if (aberta && contar) {
      return {
        rotulo: "Contar agora",
        icone: Barcode,
        aoTocar: () => void nav({ to: "/campo/contagem" }),
      };
    }
    if (fechada && gerir) {
      return {
        rotulo: "Desfazer contagem",
        icone: ClockCounterClockwise,
        rotuloCarregando: "Desfazendo…",
        carregando: ocupado === "desfazer",
        desabilitado: !c.pode_desfazer,
        aoTocar: desfazer,
        testid: "contagem-desfazer",
      };
    }
    return undefined;
  };

  return (
    <div className="est-cel">
      {confirmNode}
      <Ficha
        nome={`contagem:${id}`}
        titulo={c ? `Contagem nº ${c.numero} · ${c.nome}` : "Contagem"}
        subtitulo={c ? `${c.loja_nome}${c.area ? ` · ${c.area}` : ""}` : undefined}
        aoVoltar={() => void nav({ to: "/estoque/contagens" })}
        consulta={q}
        oque="a contagem"
        secundaria={aberta && gerir && contar ? { rotulo: "Contar", icone: Barcode, aoTocar: () => void nav({ to: "/campo/contagem" }) } : undefined}
        acao={acaoPrincipal()}
        outrasAcoes={outrasAcoes}
      >
        {c && (
          <>
            <div className="cel-cartao est-cartao">
              <div className="est-selos">
                <span className={`status ${STATUS[c.status]?.c ?? "s-draft"}`} data-testid="contagem-status">
                  {STATUS[c.status]?.l ?? c.status}
                </span>
              </div>
              <p className="est-mudo">
                Aberta em {dataHoraBR(c.iniciada_em)} por {c.criada_por || "—"}
                {c.fechada_em && <> · fechada em {dataHoraBR(c.fechada_em)} por {c.fechada_por || "—"}</>}
                {c.desfeita_em && <> · desfeita em {dataHoraBR(c.desfeita_em)} por {c.desfeita_por || "—"}</>}
                {fechada && c.desfazer_ate && c.pode_desfazer && <> · pode ser desfeita até {dataHoraBR(c.desfazer_ate)}</>}
              </p>
            </div>

            {aberta && c.pendentes_aprovacao > 0 && (
              <div className="est-aviso" role="status" data-testid="contagem-pendentes">
                <div className="est-aviso-topo">
                  <Warning aria-hidden="true" />
                  <span>
                    {c.pendentes_aprovacao} {c.pendentes_aprovacao === 1 ? "produto tem" : "produtos têm"} divergência acima de {c.regra.limite_pct} % ou de {brl(c.regra.limite_valor)}
                  </span>
                </div>
                <p style={{ margin: 0 }}>O fechamento exige a aprovação do gerente. Confira, solicite nova contagem ou aprove.</p>
                {aprovar && gerir && (
                  <div className="est-acoes-inline">
                    <Button className="cel-bt" disabled={!!ocupado} onClick={() => void fechar(true)} data-testid="contagem-aprovar-fechar">
                      <ShieldCheck aria-hidden="true" />
                      Aprovar tudo e fechar
                    </Button>
                  </div>
                )}
              </div>
            )}

            <div className="est-kpis">
              <div className="est-kpi">
                <span>Produtos contados</span>
                <strong>{c.produtos}</strong>
              </div>
              <div className="est-kpi">
                <span>Leituras · contadores</span>
                <strong>
                  {c.leituras} · {c.contadores}
                </strong>
              </div>
              <div className="est-kpi">
                <span>Com divergência</span>
                <strong>{aberta ? c.itens.filter((i) => i.contado !== "" && Number(i.ajuste) !== 0).length : c.com_diferenca}</strong>
              </div>
              {verCustos && (
                <div className="est-kpi">
                  <span>Sobra · perda</span>
                  <strong>
                    {brl(sobra)} · {brl(Math.abs(perda))}
                  </strong>
                </div>
              )}
            </div>

            {c.sugeridos.length > 0 && (
              <Secao titulo={`Rodada cíclica (${c.sugeridos.filter((s) => s.contado).length} de ${c.sugeridos.length} contados)`}>
                <div className="cel-cartao" data-testid="ciclica-rodada">
                  <ul className="lp-lista" aria-label="Produtos da rodada cíclica">
                    {c.sugeridos.map((s) => (
                      <LinhaProduto
                        key={s.item_id}
                        foto={s.foto_id}
                        nome={nomeItem(s)}
                        secundaria={juntar(s.localizacao, `Classe ${s.classe}`, MOTIVO_CICLICA[s.motivo])}
                        data-testid="ciclica-rodada-item"
                        colunas={[{ titulo: "Situação", valor: s.contado ? "Contado" : "Pendente de contagem", tom: s.contado ? "ok" : "aviso" }]}
                      >
                        {s.movimentou && (
                          <div className="est-selos">
                            <span className="status s-wait" data-testid="ciclica-rodada-movimentou">
                              Movimentado desde a contagem
                            </span>
                          </div>
                        )}
                      </LinhaProduto>
                    ))}
                  </ul>
                </div>
              </Secao>
            )}

            <div className="est-pilulas" role="group" aria-label="Filtro de itens">
              <button type="button" className={`chip ${!soDif ? "on" : ""}`} aria-pressed={!soDif} onClick={() => setSoDif(false)}>
                Todos os itens ({c.itens.length})
              </button>
              <button type="button" className={`chip ${soDif ? "on" : ""}`} aria-pressed={soDif} onClick={() => setSoDif(!soDif)} data-testid="contagem-so-diferenca">
                Apenas com divergência
              </button>
            </div>

            {c.itens.length === 0 ? (
              <div className="cel-cartao est-cartao" data-testid="contagem-sem-itens">
                <h2>Nenhum item contado ainda</h2>
                <p className="est-mudo">
                  {aberta ? "Os produtos aparecem aqui, com a divergência, assim que os contadores leem os códigos. A lista é atualizada automaticamente." : "Esta contagem não teve leituras."}
                </p>
              </div>
            ) : lista.length === 0 ? (
              <div className="cel-cartao est-cartao">
                <p className="est-mudo">Nenhum produto com divergência: todos conferem com o sistema.</p>
              </div>
            ) : (
              <div className="cel-cartao" data-testid="contagem-itens">
                <ul className="lp-lista" aria-label={`Itens da contagem nº ${c.numero}`}>
                  {lista.map((i) => {
                    const ajusteNum = Number(i.ajuste || 0);
                    const divTexto = i.contado === "" ? "—" : ajusteNum === 0 ? "Nenhuma" : sinal(i.ajuste);
                    const divTom = i.contado === "" ? undefined : ajusteNum === 0 ? "ok" : ajusteNum < 0 ? "perigo" : "aviso";
                    const conts = i.contadores.map((x) => `${x.nome}: ${qtd(x.quantidade)}`).join(" · ");
                    return (
                      <LinhaProduto
                        key={i.item_id}
                        foto={i.foto_id}
                        nome={nomeItem(i)}
                        secundaria={juntar(i.localizacao, conts, i.recontagem && "recontagem solicitada", i.aprovado && i.aprovado_por && `aprovado por ${i.aprovado_por}`)}
                        data-testid="contagem-item"
                        colunas={[
                          { titulo: "Contado", valor: i.contado === "" ? "—" : qtd(i.contado) },
                          { titulo: "Sistema", valor: i.contado === "" ? "—" : qtd(i.saldo_bip) },
                          { titulo: "Divergência", valor: divTexto, tom: divTom },
                          verCustos && i.valor ? { titulo: "Valor", valor: reais(i.valor) } : false,
                        ]}
                      >
                        <div className="est-selos">
                          <span className={`status ${SITUACAO[i.situacao]?.c ?? "s-draft"}`}>
                            {i.contado === "" ? "Aguardando recontagem" : SITUACAO[i.situacao]?.l ?? i.situacao}
                          </span>
                          {i.contado !== "" && Number(i.vendido_meio) !== 0 && (
                            <span className="pill-t">Vendido durante a contagem: {qtd(i.vendido_meio)}</span>
                          )}
                        </div>
                        {aberta && (
                          <div className="est-acoes-inline">
                            {i.contado !== "" && gerir && (
                              <Button
                                className="cel-bt"
                                disabled={!!ocupado}
                                onClick={() =>
                                  void fazer(
                                    "recontar" + i.item_id,
                                    () => api.call(api.client.POST("/contagens/{id}/recontagem", { params: { path: { id } }, body: { item_ids: [i.item_id] } })),
                                    "Recontagem solicitada: o produto aparece na lista do contador",
                                  )
                                }
                                data-testid="contagem-recontar"
                              >
                                Recontar
                              </Button>
                            )}
                            {i.situacao === "aprovar" && aprovar && (
                              <Button
                                className="cel-bt primary"
                                disabled={!!ocupado}
                                onClick={() =>
                                  void fazer(
                                    "aprovar" + i.item_id,
                                    () => api.call(api.client.POST("/contagens/{id}/aprovar", { params: { path: { id } }, body: { item_id: i.item_id } })),
                                    "Divergência aprovada",
                                  )
                                }
                                data-testid="contagem-aprovar"
                              >
                                Aprovar
                              </Button>
                            )}
                          </div>
                        )}
                      </LinhaProduto>
                    );
                  })}
                </ul>
              </div>
            )}

            <p className="est-mudo" style={{ paddingInline: 4 }}>
              Saldo no sistema = saldo no momento da leitura. Vendas posteriores são descontadas da divergência.
            </p>
          </>
        )}
      </Ficha>
    </div>
  );
}
