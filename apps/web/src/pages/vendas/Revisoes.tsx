import { msgErroSimples } from "../../lib/erro";
import "./revisoes.css";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { ArrowCounterClockwise, GitDiff, Plus } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { brl, dataHoraBR } from "../../lib/format";
import { api } from "../../lib/session";
import { Modal, Spinner, useConfirm, useToast } from "../../ui/ui";
import { FotoProduto } from "../../ui/FotoProduto";
import { ColunasProduto, comUnidade } from "../../ui/LinhaProduto";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";

const ROTULO: Record<string, string> = { adicionada: "Adicionada", removida: "Removida", alterada: "Alterada" };

/** ORC-01: aba «Revisões» do orçamento: histórico, «Nova revisão» e comparação lado a lado (coluna única no celular). */
export default function Revisoes({ id, versao, podeCriar, podeRestaurar, aoMudar }: { id: string; versao: string; podeCriar: boolean; podeRestaurar: boolean; aoMudar: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [novo, setNovo] = useState(false);
  const [motivo, setMotivo] = useState("");
  const [salvando, setSalvando] = useState(false);
  const [escolha, setEscolha] = useState<{ de?: string; para?: string }>({});

  const lista = useQuery({ queryKey: ["orc-revisoes", id], queryFn: () => api.call(api.client.GET("/orcamentos/{id}/revisoes", { params: { path: { id } } })) });
  const revisoes = lista.data ?? [];
  // padrão: a penúltima contra a última; com uma só, ela contra o orçamento como está
  const de = escolha.de ?? String(revisoes.length > 1 ? revisoes[1].numero : (revisoes[0]?.numero ?? ""));
  const para = escolha.para ?? (revisoes.length > 1 ? String(revisoes[0].numero) : "0");
  const comparar = useQuery({
    queryKey: ["orc-revisoes-cmp", id, de, para, revisoes.length],
    enabled: !!de && revisoes.length > 0,
    queryFn: () => api.call(api.client.GET("/orcamentos/{id}/revisoes/comparar", { params: { path: { id }, query: { de: Number(de), para: Number(para) } } })),
  });
  const erro = (e: unknown, msg: string) => toast(msgErroSimples(e, msg), "erro");
  const atualizar = () => {
    qc.invalidateQueries({ queryKey: ["orc-revisoes", id] });
    qc.invalidateQueries({ queryKey: ["orc-revisoes-cmp", id] });
  };

  const criar = async () => {
    setSalvando(true);
    try {
      const r = await api.call(api.client.POST("/orcamentos/{id}/revisoes", { params: { path: { id } }, body: { motivo: motivo.trim() || undefined } }));
      toast(`Revisão ${r.numero} guardada`);
      setNovo(false);
      setMotivo("");
      setEscolha({});
      atualizar();
    } catch (e) {
      erro(e, "Não foi possível guardar a revisão.");
    } finally {
      setSalvando(false);
    }
  };
  const restaurar = async (numero: number) => {
    if (!(await confirm(`Restaurar a revisão ${numero}?`, "O orçamento volta ao que estava nessa revisão. O que está nele agora fica guardado numa revisão, e nenhuma revisão é apagada.", "Restaurar"))) return;
    try {
      const r = await api.call(api.client.POST("/orcamentos/{id}/revisoes/{numero}/restaurar", { params: { path: { id, numero } }, body: { versao } }));
      toast(`Revisão ${numero} restaurada (nova revisão ${r.numero})`);
      setEscolha({});
      atualizar();
      aoMudar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível restaurar a revisão."), "erro", acaoDoConflito(e, aoMudar));
    }
  };

  if (lista.isLoading) return <Spinner />;
  if (estadoDaLista(lista, false) === "erro") return <ErroCarregar q={lista} oque="as revisões" />;
  const opcoes = (comAtual: boolean) => (
    <>
      {comAtual && <option value="0">Orçamento atual</option>}
      {revisoes.map((r) => (
        <option key={r.id} value={r.numero}>
          Revisão {r.numero}
        </option>
      ))}
    </>
  );
  const c = comparar.data;

  return (
    <div className="rev" data-testid="revisoes">
      <div className="rev-topo">
        <div>
          <h3 style={{ fontSize: 14, margin: "0 0 4px" }}>Revisões do orçamento</h3>
          <small className="muted">Cada revisão guarda um retrato do orçamento. O número e o link continuam os mesmos.</small>
        </div>
        {podeCriar && (
          <button className="btn primary" onClick={() => setNovo(true)} data-testid="nova-revisao">
            <Plus className="ic sm" /> Nova revisão
          </button>
        )}
      </div>

      <AvisoAtualizar q={lista} />
      {revisoes.length === 0 ? (
        <div className="empty" style={{ marginTop: 12 }} data-testid="revisoes-vazio">
          Nenhuma revisão ainda. Use «Nova revisão» antes de renegociar para guardar o que foi combinado.
        </div>
      ) : (
        <>
          <ul className="rev-lista" data-testid="revisoes-lista">
            {revisoes.map((r) => (
              <li key={r.id} data-testid={`revisao-${r.numero}`}>
                <div className="rev-info">
                  <b>Revisão {r.numero}</b>
                  {r.motivo && <span className="rev-motivo">{r.motivo}</span>}
                  <small className="muted">
                    {r.criada_por || "Sistema"} · {dataHoraBR(r.criada_em)} · {r.linhas} {r.linhas === 1 ? "linha" : "linhas"}
                  </small>
                </div>
                <b className="num">{brl(r.total)}</b>
                {podeRestaurar && (
                  <button className="btn ghost" onClick={() => restaurar(r.numero)} data-testid={`restaurar-${r.numero}`}>
                    <ArrowCounterClockwise className="ic sm" /> Restaurar
                  </button>
                )}
              </li>
            ))}
          </ul>

          <h3 style={{ fontSize: 14, margin: "20px 0 8px", display: "flex", alignItems: "center", gap: 6 }}>
            <GitDiff className="ic sm" /> Comparar
          </h3>
          <div className="rev-escolha">
            <label>
              <small className="muted">De</small>
              <select value={de} onChange={(e) => setEscolha({ de: e.target.value, para })} aria-label="Comparar a revisão" data-testid="comparar-de">
                {opcoes(false)}
              </select>
            </label>
            <label>
              <small className="muted">Com</small>
              <select value={para} onChange={(e) => setEscolha({ de, para: e.target.value })} aria-label="Com a revisão" data-testid="comparar-para">
                {opcoes(true)}
              </select>
            </label>
          </div>

          {comparar.isLoading && <Spinner />}
          {estadoDaLista(comparar, false) === "erro" && <ErroCarregar q={comparar} oque="a comparação" />}
          {c && (
            <div className="rev-comp" data-testid="comparacao">
              <div className="rev-par rev-cab">
                <div>
                  <small className="muted">{c.de.numero === 0 ? "Orçamento atual" : `Revisão ${c.de.numero}`}</small>
                  <b className="num">{brl(c.total_de)}</b>
                </div>
                <div>
                  <small className="muted">{c.para.numero === 0 ? "Orçamento atual" : `Revisão ${c.para.numero}`}</small>
                  <b className="num" data-testid="comparacao-total">
                    {brl(c.total_para)}
                  </b>
                </div>
              </div>
              {c.sem_mudanca ? (
                <div className="empty" data-testid="sem-mudanca">
                  Nenhuma diferença entre as duas.
                </div>
              ) : (
                <>
                  {c.linhas.length > 0 && (
                    <section aria-label="Linhas">
                      <h4>Itens</h4>
                      {c.linhas.map((l, i) => (
                        <div className={`rev-linha ${l.mudanca}`} key={`${l.item_id}-${i}`} data-testid={`linha-${l.mudanca}`}>
                          <div className="rev-linha-nome">
                            <FotoProduto id={l.foto_id} />
                            <span>
                              <span className={`rev-selo ${l.mudanca}`}>{ROTULO[l.mudanca] ?? l.mudanca}</span> <b>{l.nome}</b>
                            </span>
                          </div>
                          <div className="rev-par">
                            <div data-rotulo="Antes">{l.mudanca === "adicionada" ? <span className="muted">—</span> : <LinhaValores q={comUnidade(l.quantidade_de, l.unidade)} v={l.valor_de} d={l.desconto_de} s={l.subtotal_de} />}</div>
                            <div data-rotulo="Depois">{l.mudanca === "removida" ? <span className="muted">—</span> : <LinhaValores q={comUnidade(l.quantidade_para, l.unidade)} v={l.valor_para} d={l.desconto_para} s={l.subtotal_para} />}</div>
                          </div>
                        </div>
                      ))}
                    </section>
                  )}
                  {c.campos.length > 0 && (
                    <section aria-label="Campos">
                      <h4>Dados</h4>
                      {c.campos.map((f) => (
                        <div className="rev-campo" key={f.campo} data-testid={`campo-${f.campo}`}>
                          <small className="muted">{f.rotulo}</small>
                          <div className="rev-par">
                            <div data-rotulo="Antes">{f.campo === "total" || f.campo.startsWith("total_") || f.campo === "frete" ? brl(f.antes) : f.antes || "—"}</div>
                            <div data-rotulo="Depois">{f.campo === "total" || f.campo.startsWith("total_") || f.campo === "frete" ? brl(f.depois) : f.depois || "—"}</div>
                          </div>
                        </div>
                      ))}
                    </section>
                  )}
                  <p className="rev-dif num" data-testid="comparacao-diferenca">
                    Diferença no total: <b>{Number(c.diferenca) > 0 ? "+" : ""}{brl(c.diferenca)}</b>
                  </p>
                </>
              )}
            </div>
          )}
        </>
      )}

      <Modal
        open={novo}
        onClose={() => setNovo(false)}
        title="Nova revisão"
        footer={
          <>
            <button className="btn ghost" onClick={() => setNovo(false)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={criar} disabled={salvando} data-testid="guardar-revisao">
              Guardar revisão
            </button>
          </>
        }
      >
        <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>Guarda o orçamento como está agora (itens, preços, descontos, parcelas, validade e observações). Você continua editando o mesmo orçamento.</p>
        <label style={{ display: "block" }}>
          <small className="muted">Motivo (opcional)</small>
          <input value={motivo} onChange={(e) => setMotivo(e.target.value)} maxLength={300} placeholder="Ex.: cliente pediu desconto" style={{ width: "100%" }} data-testid="motivo-revisao" />
        </label>
      </Modal>
      {node}
    </div>
  );
}

function LinhaValores({ q, v, d, s }: { q: string; v: string; d: string; s: string }) {
  return (
    <>
      <ColunasProduto colunas={[{ titulo: "Quantidade", valor: q }, { titulo: "Preço", valor: brl(v) }, { titulo: "Total", valor: brl(s) }]} />
      {d && <small className="muted">Desconto {d}</small>}
    </>
  );
}
