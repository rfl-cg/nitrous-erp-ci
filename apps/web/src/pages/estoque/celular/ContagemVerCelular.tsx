// Revisão e fechamento de contagem no celular (CEL-12): resumo KPIs, pendências de aprovação, rodada cíclica,
// itens em LinhaProduto (Contado / Sistema / Divergência), recontagem, aprovação individual/total, fechar, cancelar e desfazer.
import { ArrowsLeftRight, Barcode, CheckCircle, ClockCounterClockwise, ShieldCheck, Warning, XCircle } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { brl, dataHoraBR } from "../../../lib/format";
import { qtd } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { useCan } from "../../../lib/session";
import { Ficha } from "../../../ui/celular/Ficha";
import { type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Secao } from "../../../ui/celular/Secao";
import { juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Button } from "../../../ui/ui";
import { EstadoSemConexao, useRolarAoTopo } from "./comum-celular";
import { MOTIVO_CICLICA, nomeItem, reais, sinal, SITUACAO_CONTAGEM, STATUS_CONTAGEM, useContagem } from "../contagensRegras";
import "./estoque-celular.css";

export default function ContagemVerCelular({ id }: { id: string }) {
  useRolarAoTopo();
  const can = useCan();
  const nav = useNavigate();
  const { q, c: carregada, soDif, setSoDif, ocupado, lista, sobra, perda, comDivergencia, motivoFechar, motivoDesfazer, fechar, desfazer, cancelar, recontar, aprovar: aprovarItem, confirmNode } = useContagem(id, true);
  const c = carregada?.id === id ? carregada : undefined;
  const semRede = !c && (q.isPaused || (q.isError && ehErroDeRede(q.error)));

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
        desabilitado: !!ocupado || !!motivoFechar,
        motivo: { id: "contagem-fechar-motivo", texto: motivoFechar },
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
        motivo: { id: "contagem-desfazer-motivo", texto: motivoDesfazer },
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
        acao={acaoPrincipal()}
        outrasAcoes={outrasAcoes}
      >
        {c && (
          <>
            <div className="cel-cartao est-cartao">
              <div className="est-selos">
                <span className={`status ${STATUS_CONTAGEM[c.status]?.c ?? "s-draft"}`} data-testid="contagem-status">
                  {STATUS_CONTAGEM[c.status]?.l ?? c.status}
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
                <strong>{comDivergencia}</strong>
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
                          <span className={`status ${SITUACAO_CONTAGEM[i.situacao]?.c ?? "s-draft"}`}>
                            {i.contado === "" ? "Aguardando recontagem" : SITUACAO_CONTAGEM[i.situacao]?.l ?? i.situacao}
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
                                onClick={() => void recontar(i.item_id)}
                                data-testid="contagem-recontar"
                              >
                                Recontar
                              </Button>
                            )}
                            {i.situacao === "aprovar" && aprovar && (
                              <Button
                                className="cel-bt primary"
                                disabled={!!ocupado}
                                onClick={() => void aprovarItem(i.item_id)}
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
