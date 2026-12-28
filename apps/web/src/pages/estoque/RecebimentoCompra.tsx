import { comUnidade, juntar, LinhaProduto } from "../../ui/LinhaProduto";
import { msgErro, msgErroSimples } from "../../lib/erro";
import { Barcode, Check } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { Schemas } from "@nitrous/api-client";
import { useState } from "react";
import { casarCodigo } from "../../lib/codigo-produto";
import { CamposLote, type LoteCampos } from "./loteComum";
import { dataHoraBR } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { Modal, useConfirm, useToast } from "../../ui/ui";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { apiNum, parseNum, qtd, virgula } from "../../lib/numeros";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";

// OE-13: recebimento parcial. Estende a gaveta da compra com o mesmo padrão da devolução ao fornecedor (sem prévia própria).
// YT-10: conferência cega (opção por loja). A tela não mostra o pedido: a pessoa conta (digitando ou com o leitor de código), anota a
// avaria, confirma a contagem, vê as divergências e só então lança o estoque.

function useInvalidarCompra() {
  const qc = useQueryClient();
  return () => {
    for (const k of ["compra", "compra-recebimento", "compra-recebimentos", "compra-devolvivel", "compras-produtos"]) qc.invalidateQueries({ queryKey: [k] }); // chave-dinamica: [rota, …] em estoque/Compras.tsx (rota = RotaCompra)
  };
}

export function ReceberCompraModal({ compraId, open, onClose }: { compraId: string; open: boolean; onClose: () => void }) {
  const toast = useToast();
  const invalidar = useInvalidarCompra();
  const info = useQuery({ queryKey: ["compra-recebimento", compraId], enabled: open, queryFn: () => api.call(api.client.GET("/compras-produtos/{id}/recebimento", { params: { path: { id: compraId } } })) });
  const [qtds, setQtds] = useState<Record<number, string>>({});
  // OE-26: lote que chegou em cada linha (começa pelo digitado na linha da compra)
  const [lotes, setLotes] = useState<Record<number, LoteCampos>>({});
  const loteDe = (l: { ordem: number; lote: string; validade: string; fabricacao: string }): LoteCampos => lotes[l.ordem] ?? { lote: l.lote, validade: l.validade, fabricacao: l.fabricacao };
  const [avarias, setAvarias] = useState<Record<number, string>>({});
  const [conferido, setConferido] = useState<Schemas["ConferenciaRecebimento"] | null>(null);
  const [codigo, setCodigo] = useState("");
  const [nfe, setNfe] = useState("");
  const [obs, setObs] = useState("");
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const [feito, setFeito] = useState<number | null>(null);

  const linhas = info.data?.itens ?? [];
  const fotoDaLinha = new Map(linhas.map((l) => [l.ordem, l.foto_id]));
  const cega = !!info.data?.conferencia_cega;
  // na conferência cega toda linha que ainda espera mercadoria entra na contagem (vazio = zero) e o que chegou é o que foi contado
  const escolhidos = cega ? linhas.filter((l) => l.recebivel) : linhas.filter((l) => (parseNum(qtds[l.ordem] ?? "") || 0) > 0);
  const contados = cega ? escolhidos.filter((l) => (parseNum(qtds[l.ordem] ?? "") || 0) > 0) : escolhidos;
  const itensDaContagem = () =>
    escolhidos.map((l) => ({
      ordem: l.ordem,
      quantidade: apiNum(qtds[l.ordem] || "0"),
      ...(avarias[l.ordem]?.trim() ? { avaria: avarias[l.ordem].trim() } : {}),
      ...(l.controla_lote && (parseNum(qtds[l.ordem] ?? "") || 0) > 0 ? { lote: loteDe(l).lote, validade: loteDe(l).validade || undefined, fabricacao: loteDe(l).fabricacao || undefined } : {}),
    }));
  const lerCodigo = (bruto: string) => {
    const texto = bruto.trim();
    if (!texto) return;
    const r = casarCodigo(texto, linhas.map((l) => ({ id: l.item_id, codigo: l.codigo, codigo_barras: l.codigo_barras })));
    const alvo = r.resultado === "unico" ? linhas.find((l) => l.item_id === r.candidatos[0].item.id && l.recebivel) : undefined;
    if (!alvo) {
      toast(r.resultado === "ambiguo" ? "Código em mais de um produto: digite a quantidade na linha certa." : "Este código não está entre os itens a receber desta compra.", "erro");
      return;
    }
    setQtds((q) => ({ ...q, [alvo.ordem]: virgula(String((parseNum(q[alvo.ordem] ?? "") || 0) + 1)) }));
    setCodigo("");
  };
  const fechar = () => {
    setQtds({});
    setAvarias({});
    setConferido(null);
    setCodigo("");
    setLotes({});
    setNfe("");
    setObs("");
    setErro("");
    setFeito(null);
    onClose();
  };

  // YT-10: confirma a contagem (não grava nada) e mostra as divergências
  const confirmarContagem = async () => {
    if (contados.length === 0) return setErro("Informe a contagem de pelo menos um item (zero, se não recebido).");
    setEnviando(true);
    setErro("");
    try {
      setConferido(await api.call(api.client.POST("/compras-produtos/{id}/recebimentos/conferir", { params: { path: { id: compraId } }, body: { itens: itensDaContagem() } })));
    } catch (e) {
      const msg = msgErro(e, "Não foi possível conferir a contagem");
      setErro(msg);
      toast(msg, "erro");
    } finally {
      setEnviando(false);
    }
  };

  const enviar = async (restante: boolean) => {
    if (!restante && escolhidos.length === 0) return setErro("Informe a quantidade de pelo menos um item.");
    setEnviando(true);
    setErro("");
    try {
      const r = await comGerente((codigo_gerente) =>
        api.call(
          api.client.POST("/compras-produtos/{id}/recebimentos", {
            params: { path: { id: compraId } },
            body: {
              restante,
              nfe_numero: nfe,
              observacao: obs,
              codigo_gerente,
              itens: restante ? [] : cega ? itensDaContagem() : escolhidos.map((l) => ({ ordem: l.ordem, quantidade: apiNum(qtds[l.ordem]), ...(l.controla_lote ? { lote: loteDe(l).lote, validade: loteDe(l).validade || undefined, fabricacao: loteDe(l).fabricacao || undefined } : {}) })),
            },
          }),
        ),
      );
      if (!r) return;
      invalidar();
      setFeito(r.codigo);
    } catch (e) {
      const msg = msgErro(e, "Não foi possível registrar o recebimento");
      setErro(msg);
      toast(msg, "erro");
    } finally {
      setEnviando(false);
    }
  };

  const rodape =
    feito !== null ? (
      <button className="btn primary" onClick={fechar} data-testid="recebimento-fechar">
        Fechar
      </button>
    ) : (
      <>
        <button className="btn ghost" onClick={fechar}>
          Cancelar
        </button>
        {info.data?.pode_receber && cega && !conferido && (
          <button className="btn primary" onClick={confirmarContagem} disabled={enviando || contados.length === 0} data-testid="confirmar-contagem">
            <Check className="ic" />
            Confirmar contagem
          </button>
        )}
        {info.data?.pode_receber && cega && conferido && (
          <>
            <button className="btn" onClick={() => setConferido(null)} disabled={enviando} data-testid="recontar">
              Recontar
            </button>
            <button className="btn primary" onClick={() => enviar(false)} disabled={enviando || !conferido.pode_lancar} data-testid="lancar-contagem">
              Lançar estoque
            </button>
          </>
        )}
        {info.data?.pode_receber && !cega && (
          <>
            <button className="btn" onClick={() => enviar(true)} disabled={enviando} data-testid="receber-restante">
              Receber o restante
            </button>
            <button className="btn primary" onClick={() => enviar(false)} disabled={enviando || escolhidos.length === 0} data-testid="confirmar-recebimento">
              <Check className="ic" />
              Confirmar recebimento
            </button>
          </>
        )}
      </>
    );

  return (
    <Modal open={open} onClose={fechar} title={`Receber mercadoria${info.data ? ` · compra nº ${info.data.numero}` : ""}`} footer={rodape} wide>
      {gerenteNode}
      {feito !== null ? (
        <div data-testid="recebimento-feito">
          <h3 style={{ marginTop: 0 }}>
            <Check className="ic" /> Recebimento nº {feito} registrado
          </h3>
          <p>O estoque registrou apenas o recebido; o restante continua pendente na compra.</p>
        </div>
      ) : estadoDaLista(info, false) === "erro" ? (
        <ErroCarregar q={info} oque="os itens da compra" />
      ) : info.isLoading || !info.data ? (
        <p className="muted" role="status">Carregando…</p>
      ) : !info.data.pode_receber ? (
        <p className="erro-txt" role="alert">
          {info.data.motivo}
        </p>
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
        </div>
      )}
    </Modal>
  );
}

// Histórico de recebimentos na gaveta da compra, com o estorno de cada um.
export function RecebimentosDaCompra({ compraId, recebimento }: { compraId: string; recebimento: string }) {
  const can = useCan();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const invalidar = useInvalidarCompra();
  const lista = useQuery({ queryKey: ["compra-recebimentos", compraId], queryFn: () => api.call(api.client.GET("/compras-produtos/{id}/recebimentos", { params: { path: { id: compraId } } })) });
  const estornar = async (id: string, codigo: number) => {
    if (!(await confirm(`Estornar o recebimento nº ${codigo}?`, "A entrada de estoque é estornada e as linhas voltam a ficar pendentes.", "Estornar", true))) return;
    try {
      await api.call(api.client.POST("/compras-produtos/{id}/recebimentos/{recebimento_id}/estornar", { params: { path: { id: compraId, recebimento_id: id } } }));
      toast(`Recebimento nº ${codigo} estornado`);
      invalidar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível estornar."), "erro");
    }
  };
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
      <ul className="mini-list">
        {lista.data.map((r) => (
          <li key={r.id} style={r.estornado ? { opacity: 0.6, textDecoration: "line-through" } : undefined}>
            <span>
              nº {r.codigo} · {dataHoraBR(r.recebido_em)}
              {r.nfe_numero ? ` · NF ${r.nfe_numero}` : ""}
            </span>
            <span>
              {r.itens.map((i) => `${qtd(i.quantidade)} ${i.nome}${i.qtd_esperada && i.qtd_esperada !== i.quantidade ? ` (esperado ${qtd(i.qtd_esperada)})` : ""}${i.avaria ? ` · avaria: ${i.avaria}` : ""}`).join(", ")}
              {r.conferencia_cega ? " · conferência cega" : ""}
            </span>
            {!r.estornado && can("estoque.compras.editar") && (
              <button className="btn ghost" onClick={() => estornar(r.id, r.codigo)} data-testid={`estornar-recebimento-${r.codigo}`}>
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
