import { Barcode, Check } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { lazy, Suspense } from "react";
import { msgErroSimples } from "../../lib/erro";
import { dataHoraBR } from "../../lib/format";
import { parseNum, qtd } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { comUnidade, juntar, LinhaProduto } from "../../ui/LinhaProduto";
import { Modal, Spinner, useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { CamposLote } from "./loteComum";
import { useRecebimentoCelularAtivo } from "./recebimentoAtivo";
import { useInvalidarCompra, useRecebimentoCompra } from "./recebimentoRegras";

// OE-13: recebimento parcial. Estende a gaveta da compra com o mesmo padrão da devolução ao fornecedor (sem prévia própria).
// YT-10: conferência cega (opção por loja). A tela não mostra o pedido: a pessoa conta (digitando ou com o leitor de código), anota a
// avaria, confirma a contagem, vê as divergências e só então lança o estoque.
// CEL-11: lógica extraída para `recebimentoRegras.ts`; no celular abre `celular/RecebimentoCelular.tsx` sob demanda.

const RecebimentoCelular = lazy(() => import("./celular/RecebimentoCelular"));

export function ReceberCompraModal({ compraId, open, onClose }: { compraId: string; open: boolean; onClose: () => void }) {
  const modo = useModoUI();
  const recebimentoAtivo = useRecebimentoCelularAtivo();
  const celular = modo === "celular" || recebimentoAtivo;
  if (celular) {
    return open ? (
      <Suspense fallback={<div role="status" aria-live="polite" style={{ position: "fixed", inset: 0, display: "grid", placeItems: "center", background: "var(--bg)", zIndex: 80 }}><Spinner /></div>}>
        <RecebimentoCelular compraId={compraId} open={open} onClose={onClose} />
      </Suspense>
    ) : null;
  }
  return <ReceberCompraModalMesa compraId={compraId} open={open} onClose={onClose} />;
}

function ReceberCompraModalMesa({ compraId, open, onClose }: { compraId: string; open: boolean; onClose: () => void }) {
  const r = useRecebimentoCompra(compraId, open, onClose);
  const { info, linhas, fotoDaLinha, cega, qtds, setQtds, setLotes, lotes, loteDe, avarias, setAvarias, conferido, setConferido, codigo, setCodigo, nfe, setNfe, obs, setObs, erro, enviando, gerenteNode, feito, escolhidos, contados, lerCodigo, confirmarContagem, enviar, fechar, reenvio, avisoSemResposta } = r;

  const rodape =
    feito !== null ? (
      <button className="btn primary" onClick={() => fechar()} data-testid="recebimento-fechar">
        Fechar
      </button>
    ) : (
      <>
        <button className="btn ghost" onClick={() => fechar()}>
          Cancelar
        </button>
        {info.data?.pode_receber && cega && !conferido && (
          <button className="btn primary" onClick={() => void confirmarContagem()} disabled={enviando || contados.length === 0} data-testid="confirmar-contagem">
            <Check className="ic" />
            Confirmar contagem
          </button>
        )}
        {info.data?.pode_receber && cega && conferido && (
          <>
            <button className="btn" onClick={() => setConferido(null)} disabled={enviando} data-testid="recontar">
              Recontar
            </button>
            <button className="btn primary" onClick={() => void enviar(false)} disabled={enviando || !conferido.pode_lancar} data-testid="lancar-contagem">
              Lançar estoque
            </button>
          </>
        )}
        {info.data?.pode_receber && !cega && (
          <>
            <button className="btn" onClick={() => void enviar(true)} disabled={enviando} data-testid="receber-restante">
              Receber o restante
            </button>
            <button className="btn primary" onClick={() => void enviar(false)} disabled={enviando || (escolhidos.length === 0 && !reenvio)} data-testid="confirmar-recebimento">
              <Check className="ic" />
              Confirmar recebimento
            </button>
          </>
        )}
      </>
    );

  return (
    <Modal open={open} onClose={() => fechar()} title={`Receber mercadoria${info.data ? ` · compra nº ${info.data.numero}` : ""}`} footer={rodape} wide>
      {gerenteNode}
      {feito !== null ? (
        <div data-testid="recebimento-feito">
          <h3 style={{ marginTop: 0 }}>
            <Check className="ic" /> Recebimento nº {feito.codigo} registrado
          </h3>
          <p>O estoque registrou apenas o recebido; o restante continua pendente na compra.</p>
        </div>
      ) : estadoDaLista(info, false) === "erro" ? (
        <ErroCarregar q={info} oque="os itens da compra" />
      ) : info.isLoading || !info.data ? (
        <p className="muted" role="status">Carregando…</p>
      ) : !info.data.pode_receber ? (
        <>
          <p className="erro-txt" role="alert">
            {info.data.motivo}
          </p>
          {avisoSemResposta && (
            <p className="muted" role="status" data-testid="recebimento-sem-resposta">
              {avisoSemResposta}
            </p>
          )}
        </>
      ) : (
        <div>
          {cega ? (
            conferido ? (
              <div data-testid="conferencia-resultado">
                <p className="muted" style={{ marginTop: 0 }}>
                  Contagem confirmada. Confira as divergências; o estoque só é atualizado no lançamento.
                </p>
                <ul className="lp-lista">
                  {conferido.linhas.map((d) => {
                    const dif = parseNum(d.diferenca);
                    return (
                      <LinhaProduto
                        key={d.ordem}
                        data-testid={`divergencia-${d.ordem}`}
                        data-situacao={d.situacao}
                        foto={fotoDaLinha.get(d.ordem)}
                        nome={d.nome}
                        colunas={[
                          { titulo: "Pendente", valor: comUnidade(qtd(d.pendente), d.unidade) },
                          { titulo: "Contado", valor: comUnidade(qtd(d.contado), d.unidade) },
                          { titulo: "Divergência", valor: d.situacao === "ok" ? "Nenhuma" : `${d.situacao === "falta" ? "−" : "+"} ${comUnidade(qtd(String(Math.abs(dif))), d.unidade)}`, tom: d.situacao === "ok" ? "mudo" : "perigo" },
                        ]}
                      >
                        <span className={d.situacao === "ok" ? "muted" : "erro-txt"} role={d.situacao === "ok" ? undefined : "alert"}>
                          {d.situacao === "ok" ? "Confere com o pedido" : d.situacao === "falta" ? "Continua pendente na compra" : "Excede o pedido"}
                        </span>
                        {d.avaria && <small>Avaria: {d.avaria}</small>}
                      </LinhaProduto>
                    );
                  })}
                </ul>
                {!conferido.pode_lancar && (
                  <p className="erro-txt" role="alert">
                    {conferido.motivo}
                  </p>
                )}
              </div>
            ) : (
              <>
                <p className="muted" style={{ marginTop: 0 }}>
                  {info.data.fornecedor_nome}. Conferência cega: conte a mercadoria e informe a quantidade de cada item (zero, se não recebido). Cada leitura do código soma 1. O pedido só é exibido após a confirmação da contagem.
                </p>
                <label style={{ display: "flex", gap: 8, alignItems: "center", marginBottom: 12 }}>
                  <Barcode className="ic" aria-hidden />
                  <input
                    style={{ flex: 1, fontSize: 16 }}
                    value={codigo}
                    onChange={(e) => setCodigo(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") {
                        e.preventDefault();
                        lerCodigo(codigo);
                      }
                    }}
                    placeholder="Ler código de barras"
                    inputMode="text"
                    autoComplete="off"
                    aria-label="Código de barras lido"
                    data-testid="leitor-codigo"
                  />
                </label>
                <ul className="lp-lista">
                  {linhas.map((l) => (
                    <LinhaProduto key={l.ordem} foto={l.foto_id} nome={l.nome} secundaria={juntar(l.codigo, l.unidade)}>
                      {l.controla_lote && l.recebivel && <CamposLote nome={l.nome} valor={loteDe(l)} onChange={(v) => setLotes({ ...lotes, [l.ordem]: v })} />}
                      {l.recebivel ? (
                        <span style={{ display: "grid", gap: 6, gridTemplateColumns: "110px 1fr", alignItems: "center" }}>
                          <input className="cell num" style={{ textAlign: "right", fontSize: 16 }} inputMode="decimal" value={qtds[l.ordem] ?? ""} placeholder="0" onChange={(e) => setQtds({ ...qtds, [l.ordem]: e.target.value })} aria-label={`Quantidade contada de ${l.nome}`} data-testid={`contado-${l.ordem}`} />
                          <input style={{ fontSize: 16 }} maxLength={200} value={avarias[l.ordem] ?? ""} placeholder="Avaria (opcional)" onChange={(e) => setAvarias({ ...avarias, [l.ordem]: e.target.value })} aria-label={`Avaria de ${l.nome}`} />
                        </span>
                      ) : (
                        <span className="muted">já recebido</span>
                      )}
                    </LinhaProduto>
                  ))}
                </ul>
              </>
            )
          ) : (
            <>
              <p className="muted" style={{ marginTop: 0 }}>
                {info.data.fornecedor_nome}. A quantidade é informada na unidade da compra; o recebimento não altera o financeiro.
              </p>
              <ul className="lp-lista">
                {linhas.map((l) => (
                  <LinhaProduto
                    key={l.ordem}
                    foto={l.foto_id}
                    nome={l.nome}
                    secundaria={juntar(
                      l.codigo,
                      parseNum(l.maximo) > parseNum(l.pendente) && `aceita até ${qtd(l.maximo)} (tolerância de ${qtd(info.data.tolerancia_pct)} %)`,
                      parseNum(l.recebido_a_mais) > 0 && `recebido a mais: +${qtd(l.recebido_a_mais)}`,
                    )}
                    colunas={[
                      { titulo: "Pedido", valor: comUnidade(qtd(l.pedido), l.unidade) },
                      { titulo: "Recebido", valor: comUnidade(qtd(l.recebido), l.unidade) },
                      { titulo: "Pendente", valor: comUnidade(qtd(l.pendente), l.unidade) },
                    ]}
                  >
                    {l.controla_lote && parseNum(l.pendente) > 0 && (
                      <CamposLote nome={l.nome} valor={loteDe(l)} onChange={(v) => setLotes({ ...lotes, [l.ordem]: v })} />
                    )}
                    {parseNum(l.pendente) > 0 ? (
                      <span style={{ display: "inline-flex", gap: 6, alignItems: "center" }}>
                        <input className="cell num" style={{ width: 110, textAlign: "right" }} inputMode="decimal" value={qtds[l.ordem] ?? ""} placeholder="0" onChange={(e) => setQtds({ ...qtds, [l.ordem]: e.target.value })} aria-label={`Quantidade recebida de ${l.nome}`} />
                        <button type="button" className="btn ghost" onClick={() => setQtds({ ...qtds, [l.ordem]: l.pendente })} aria-label={`Receber tudo de ${l.nome}`}>
                          Tudo
                        </button>
                      </span>
                    ) : (
                      <span className="muted">já recebido</span>
                    )}
                  </LinhaProduto>
                ))}
              </ul>
            </>
          )}
          <label style={{ display: "grid", gap: 4, marginTop: 12 }}>
            <small>Nota fiscal desta entrega</small>
            <input value={nfe} onChange={(e) => setNfe(e.target.value)} maxLength={20} aria-label="Nota fiscal da entrega" />
          </label>
          <label style={{ display: "grid", gap: 4, marginTop: 8 }}>
            <small>Observação</small>
            <input value={obs} onChange={(e) => setObs(e.target.value)} maxLength={300} aria-label="Observação do recebimento" />
          </label>
          {erro && (
            <p className="erro-txt" role="alert">
              {erro}
            </p>
          )}
          {avisoSemResposta && (
            <p className="muted" role="status" data-testid="recebimento-sem-resposta">
              {avisoSemResposta}
            </p>
          )}
        </div>
      )}
    </Modal>
  );
}

// Histórico de recebimentos na gaveta da compra, com o estorno de cada um.
export function RecebimentosDaCompra({ compraId, recebimento }: { compraId: string; recebimento: string }) {
  const can = useCan();
  const celular = useModoUI() === "celular";
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const invalidar = useInvalidarCompra();
  const lista = useQuery({ queryKey: ["compra-recebimentos", compraId], queryFn: () => api.call(api.client.GET("/compras-produtos/{id}/recebimentos", { params: { path: { id: compraId } } })) });
  const { executar: estornar, ocupado: estornando } = useAcaoUnica(async (id: string, codigo: number) => {
    if (!(await confirm(`Estornar o recebimento nº ${codigo}?`, "A entrada de estoque é estornada e as linhas voltam a ficar pendentes.", "Estornar", true, "Cancelar", celular))) return;
    try {
      await api.call(api.client.POST("/compras-produtos/{id}/recebimentos/{recebimento_id}/estornar", { params: { path: { id: compraId, recebimento_id: id } } }));
      toast(`Recebimento nº ${codigo} estornado`);
      invalidar(compraId);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível estornar."), "erro");
    }
  });
  const rotulo: Record<string, string> = { pendente: "nada recebido", em_parte: "recebida em parte", recebida: "recebida" };
  if (estadoDaLista(lista, false) === "erro")
    return (
      <div className="sec">
        <h3>Recebimentos · {rotulo[recebimento] ?? recebimento}</h3>
        <ErroCarregar q={lista} oque="os recebimentos" />
      </div>
    );
  if (!lista.data?.length) return null;
  return (
    <div className="sec" data-testid="recebimentos-da-compra">
      <h3>Recebimentos · {rotulo[recebimento] ?? recebimento}</h3>
      <ul className="mini-list rec-hist-lista">
        {lista.data.map((r) => (
          <li key={r.id} style={r.estornado ? { opacity: 0.6, textDecoration: "line-through" } : undefined}>
            <span>
              nº {r.codigo} · {dataHoraBR(r.recebido_em)}
              {r.nfe_numero ? ` · NF ${r.nfe_numero}` : ""}
            </span>
            <span>
              {r.itens.map((i) => `${qtd(i.quantidade)} ${i.nome}${i.qtd_esperada && i.qtd_esperada !== i.quantidade ? ` (esperado ${qtd(i.qtd_esperada)})` : ""}${i.avaria ? ` · avaria: ${i.avaria}` : ""}`).join(", ")}
              {r.conferencia_cega ? " · conferência cega" : ""}
              {celular && r.observacao ? ` · ${r.observacao}` : ""}
            </span>
            {!r.estornado && can("estoque.compras.editar") && (
              <button className="btn ghost" disabled={estornando} onClick={() => void estornar(r.id, r.codigo)} data-testid={`estornar-recebimento-${r.codigo}`}>
                Estornar
              </button>
            )}
          </li>
        ))}
      </ul>
      {node}
    </div>
  );
}
