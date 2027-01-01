import { comUnidade, LinhaProduto } from "../../ui/LinhaProduto";
import { msgErro } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { Check } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { brl, dataHoraBR } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { Modal, useToast } from "../../ui/ui";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { NotaDaDevolucao } from "../fiscal/NotaDaDevolucao";
import { apiNum, decimalEditavel, parseNum } from "../../lib/numeros";
import { useFormatosGerais } from "../../lib/gerais";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";

// OE-20: devolução ao fornecedor. Estende a gaveta da compra com o mesmo padrão da devolução de venda (sem prévia própria).

type Feita = Schemas["DevolucaoCompra"];
const DevolucaoCompraCelular = lazy(() => import("./celular/DevolucaoCompraCelular"));

export function useDevolucaoCompra(compraId: string, open: boolean, onClose: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  // erro-silencioso: erro exibido via estadoDaLista + ErroCarregar em DevolucaoCompraModal e DevolucaoCompraCelular
  const info = useQuery({ queryKey: ["compra-devolvivel", compraId], enabled: open, queryFn: () => api.call(api.client.GET("/compras-produtos/{id}/devolucao", { params: { path: { id: compraId } } })) });
  const [qtds, setQtds] = useState<Record<number, string>>({});
  const [obs, setObs] = useState("");
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const intencao = useIntencao();
  const [feita, setFeita] = useState<Feita | null>(null);

  const linhas = info.data?.itens ?? [];
  const escolhidos = linhas.filter((l) => (parseNum(qtds[l.ordem] ?? "") || 0) > 0);
  const estimado = escolhidos.reduce((s, l) => s + (parseNum(qtds[l.ordem] ?? "") || 0) * parseNum(l.valor_unit), 0);
  const fechar = () => {
    setQtds({});
    setObs("");
    setErro("");
    setFeita(null);
    onClose();
  };

  const confirmar = async () => {
    if (escolhidos.length === 0) {
      setErro("Informe a quantidade de pelo menos um item.");
      return;
    }
    setEnviando(true);
    setErro("");
    try {
      const body = { observacao: obs, itens: escolhidos.map((l) => ({ ordem: l.ordem, quantidade: apiNum(qtds[l.ordem]) })) };
      const d = await intencao({ id: compraId, body }, (chave) =>
        api.call(api.client.POST("/compras-produtos/{id}/devolucoes", { params: { path: { id: compraId }, header: cabecalhoIdempotencia(chave) }, body })),
      );
      qc.invalidateQueries({ queryKey: ["compra"] });
      qc.invalidateQueries({ queryKey: ["compra-devolucoes"] });
      qc.invalidateQueries({ queryKey: ["compra-devolvivel"] });
      qc.invalidateQueries({ queryKey: ["compras-produtos"] }); // chave-dinamica: [rota, …] em estoque/Compras.tsx (rota = RotaCompra)
      setFeita(d);
    } catch (e) {
      const msg = msgErro(e, "Não foi possível registrar a devolução");
      setErro(msg);
      toast(msg, "erro");
    } finally {
      setEnviando(false);
    }
  };

  return { info, qtds, setQtds, obs, setObs, erro, enviando, feita, linhas, escolhidos, estimado, fechar, confirmar };
}

export type EstadoDevolucaoCompra = ReturnType<typeof useDevolucaoCompra>;

export function DevolucaoCompraModal({ compraId, open, onClose, temNotaOrigem }: { compraId: string; open: boolean; onClose: () => void; temNotaOrigem: boolean }) {
  const fmt = useFormatosGerais();
  const can = useCan();
  const celular = useModoUI() === "celular";
  const d = useDevolucaoCompra(compraId, open, onClose);

  if (celular) {
    return (
      <Suspense fallback={null}>
        <DevolucaoCompraCelular open={open} temNotaOrigem={temNotaOrigem} d={d} />
      </Suspense>
    );
  }

  const rodape = d.feita ? (
    <button className="btn primary" onClick={d.fechar} data-testid="devolucao-compra-fechar">
      Fechar
    </button>
  ) : (
    <>
      <button className="btn ghost" onClick={d.fechar}>
        Cancelar
      </button>
      {d.info.data?.pode_devolver && (
        <button className="btn primary" onClick={() => void d.confirmar()} disabled={d.enviando || d.escolhidos.length === 0} data-testid="confirmar-devolucao-compra">
          <Check className="ic" />
          Confirmar devolução
        </button>
      )}
    </>
  );

  return (
    <Modal open={open} onClose={d.fechar} title={`Devolver ao fornecedor${d.info.data ? ` · compra nº ${d.info.data.numero}` : ""}`} footer={rodape} wide>
      {d.feita ? (
        <div data-testid="devolucao-compra-feita">
          <h3 style={{ marginTop: 0 }}>
            <Check className="ic" /> Devolução nº {d.feita.codigo} registrada
          </h3>
          <p>
            <b className="num">{brl(d.feita.valor)}</b> · {d.feita.estoque_devolvido ? "baixado do estoque" : "sem saída de estoque"}
          </p>
          {parseNum(d.feita.abatido) > 0 && <p>Abatido das contas a pagar da compra: {brl(d.feita.abatido)}.</p>}
          {parseNum(d.feita.a_receber) > 0 && (
            <p>
              A compra já estava paga: o fornecedor deve {brl(d.feita.a_receber)}, lançado em contas a receber.{" "}
              {can("financeiro.receber.ver") && (
                <Link className="btn" to="/financeiro/contas-a-receber" search={{ origem: "devolucao_compra", origem_id: d.feita.id } as never}>
                  Ver no financeiro
                </Link>
              )}
            </p>
          )}
          <small className="muted">{d.feita.nota_devolucao}</small>
          <NotaDaDevolucao tipo="compra" id={d.feita.id} notaId={d.feita.nota_fiscal_id} podeGerar={temNotaOrigem} />
        </div>
      ) : estadoDaLista(d.info, false) === "erro" ? (
        <ErroCarregar q={d.info} oque="os itens da compra" />
      ) : d.info.isLoading || !d.info.data ? (
        <p className="muted" role="status">Carregando…</p>
      ) : !d.info.data.pode_devolver ? (
        <p className="erro-txt" role="alert">
          {d.info.data.motivo}
        </p>
      ) : (
        <div>
          <p className="muted" style={{ marginTop: 0 }}>
            {d.info.data.fornecedor_nome} · já devolvido {brl(d.info.data.ja_devolvido)}. A quantidade é informada na unidade da compra.
          </p>
          <ul className="lp-lista">
            {d.linhas.map((l) => (
              <LinhaProduto
                key={l.ordem}
                foto={l.foto_id}
                nome={l.nome}
                secundaria={l.codigo}
                colunas={[
                  { titulo: "Comprado", valor: comUnidade(fmt.qtd(l.comprado), l.unidade) },
                  { titulo: "Devolvido", valor: comUnidade(fmt.qtd(l.devolvido), l.unidade) },
                  { titulo: "Preço", valor: fmt.valorUnit(l.valor_unit) },
                ]}
              >
                {parseNum(l.disponivel) > 0 ? (
                  <span style={{ display: "inline-flex", gap: 6, alignItems: "center" }}>
                    <input className="cell num" style={{ width: 110, textAlign: "right" }} inputMode="decimal" value={d.qtds[l.ordem] ?? ""} placeholder="0" onChange={(e) => d.setQtds({ ...d.qtds, [l.ordem]: e.target.value })} aria-label={`Quantidade a devolver de ${l.nome}`} />
                    <button type="button" className="btn ghost" onClick={() => d.setQtds({ ...d.qtds, [l.ordem]: decimalEditavel(l.disponivel, 0) })} aria-label={`Devolver tudo de ${l.nome}`}>
                      Tudo
                    </button>
                  </span>
                ) : (
                  <span className="muted">já devolvido</span>
                )}
              </LinhaProduto>
            ))}
          </ul>
          <label style={{ display: "grid", gap: 4, marginTop: 12 }}>
            <small>Observação</small>
            <input value={d.obs} onChange={(e) => d.setObs(e.target.value)} maxLength={300} aria-label="Observação da devolução" />
          </label>
          {d.erro && (
            <p className="erro-txt" role="alert">
              {d.erro}
            </p>
          )}
          <p style={{ marginBottom: 0 }}>
            A devolver: <b className="num">{d.linhas.some((l) => !l.valor_unit) ? "—" : brl(d.estimado)}</b>
          </p>
          <small className="muted">{d.info.data.nota_devolucao}</small>
        </div>
      )}
    </Modal>
  );
}

// Lista das devoluções ao fornecedor na gaveta da compra.
export function DevolucoesDaCompra({ compraId, temNotaOrigem }: { compraId: string; temNotaOrigem: boolean }) {
  const lista = useQuery({ queryKey: ["compra-devolucoes", compraId], queryFn: () => api.call(api.client.GET("/compras-produtos/{id}/devolucoes", { params: { path: { id: compraId } } })) });
  const selecionada = new URLSearchParams(window.location.search).get("devolucao");
  const retorno = useRef<HTMLLIElement>(null);
  useEffect(() => {
    retorno.current?.scrollIntoView({ block: "nearest" });
    retorno.current?.focus({ preventScroll: true });
  }, [selecionada, lista.data]);
  if (estadoDaLista(lista, false) === "erro")
    return (
      <div className="sec">
        <h3>Devoluções ao fornecedor</h3>
        <ErroCarregar q={lista} oque="as devoluções" />
      </div>
    );
  if (!lista.data?.length) return null;
  return (
    <div className="sec" data-testid="devolucoes-da-compra">
      <h3>Devoluções ao fornecedor</h3>
      <ul className="mini-list">
        {lista.data.map((d) => (
          <li key={d.id} ref={d.id === selecionada ? retorno : undefined} tabIndex={d.id === selecionada ? -1 : undefined} style={{ flexWrap: "wrap", gap: 8 }}>
            <span>
              nº {d.codigo} · {dataHoraBR(d.devolvido_em)}
            </span>
            <b className="num">{brl(d.valor)}</b>
            <NotaDaDevolucao tipo="compra" id={d.id} notaId={d.nota_fiscal_id} podeGerar={temNotaOrigem} />
          </li>
        ))}
      </ul>
    </div>
  );
}
