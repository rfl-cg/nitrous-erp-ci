import { CelulaProduto } from "../../ui/LinhaProduto";
import { usePodeImprimir } from "../../lib/session";
import { useQuery } from "@tanstack/react-query";
import { Printer } from "@phosphor-icons/react";
import { useEffect, useState } from "react";
import { api } from "../../lib/session";
import { ErroApoio } from "../../ui/ErroCarregar";
import { digits } from "../../lib/format";
import { Field, Input, Modal, Select } from "../../ui/ui";
import { Impressao, type Dados } from "../itens/etiquetaImpressao";
import { useTabelas } from "../itens/comum";
import { parseNum, qtd } from "../../lib/numeros";
import type { LoteSaldo } from "./loteComum";

const MAX_ETIQUETAS = 500;

/** Estoque › Lotes › «Etiquetar»: imprime etiquetas do lote (lote, validade e preço, com o promocional quando a tabela escolhida for menor que a padrão). Reaproveita os modelos e a impressão de Cadastros › Etiquetas de produtos (ETQ-01). */
export function EtiquetarLote({ lote, onClose }: { lote: LoteSaldo | null; onClose: () => void }) {
  const tabelas = useTabelas();
  const podeImp = usePodeImprimir()("itens.produtos");
  const modelos = useQuery({ queryKey: ["modelos-etiqueta"], queryFn: () => api.call(api.client.GET("/modelos-etiqueta")), enabled: !!lote });
  const [modeloId, setModeloId] = useState("");
  const [tabela, setTabela] = useState("");
  const [quantidade, setQuantidade] = useState("1");
  const [imprimindo, setImprimindo] = useState<{ cfg: NonNullable<typeof modelos.data>[number]["config"]; itens: Dados[] } | null>(null);
  useEffect(() => {
    if (lote) setQuantidade(String(Math.max(1, Math.min(MAX_ETIQUETAS, Math.floor(parseNum(lote.saldo))))));
  }, [lote]);
  const item = useQuery({
    queryKey: ["etiqueta-lote-item", lote?.item_id, tabela],
    queryFn: () => api.call(api.client.GET("/etiquetas/itens", { params: { query: { ids: lote!.item_id, tabela_id: tabela || undefined, per_page: 1 } } })),
    enabled: !!lote,
  });
  const modelo = modelos.data?.find((m) => m.id === modeloId) ?? modelos.data?.[0];
  const n = Math.floor(parseNum(quantidade) || 0);
  const it = item.data?.items[0];
  const imprimir = () => {
    if (!lote || !modelo || !it) return;
    const menor = parseNum(it.valor) < parseNum(it.valor_padrao);
    const d: Dados = { nome: it.nome, codigo: it.codigo, codigo_barras: it.codigo_barras, valor: it.valor, lote: lote.codigo, validade: lote.validade, valor_de: menor ? it.valor_padrao : undefined, promocional: menor, localizacao: it.localizacao };
    setImprimindo({ cfg: modelo.config, itens: Array.from({ length: n }, () => d) });
  };
  const semModelo = !modelos.isLoading && !modelos.data?.length;
  return (
    <>
      <Modal
        open={!!lote}
        onClose={onClose}
        title="Etiquetar lote"
        footer={
          <>
            <button className="btn" onClick={onClose}>
              Cancelar
            </button>
            {podeImp && (
              <button className="btn primary" onClick={imprimir} disabled={!modelo || !it || n < 1 || n > MAX_ETIQUETAS} data-testid="imprimir-etiqueta-lote">
                <Printer className="ic" />
                Imprimir {n > 0 ? `${n} etiqueta${n > 1 ? "s" : ""}` : "etiquetas"}
              </button>
            )}
          </>
        }
      >
        {lote && (
          <div className="lote-escolha">
            <p className="lote-sub">
              <CelulaProduto foto={lote.foto_id}>{lote.item_nome} · lote <b className="mono">{lote.codigo}</b> · saldo {qtd(lote.saldo)} {lote.unidade}</CelulaProduto>
            </p>
            <ErroApoio consultas={[[modelos, "os modelos de etiqueta"], [tabelas, "as tabelas de preço"], [item, "o preço do item"]]} />
            {semModelo && <p className="muted">Crie um modelo em Cadastros › Etiquetas de produtos para imprimir.</p>}
            <div className="fgrid">
              <Field label="Modelo de etiqueta" req>
                <Select value={modelo?.id ?? ""} onChange={(e) => setModeloId(e.target.value)} options={(modelos.data ?? []).map((m) => ({ value: m.id, label: m.nome }))} placeholder={semModelo ? "Sem modelos" : undefined} aria-label="Modelo de etiqueta" />
              </Field>
              <Field label="Tabela de preço" hint="Menor que a padrão sai como promocional">
                <Select value={tabela} onChange={(e) => setTabela(e.target.value)} placeholder="Tabela padrão" options={(tabelas.data ?? []).filter((t) => !t.padrao).map((t) => ({ value: t.id, label: t.nome }))} aria-label="Tabela de preço" />
              </Field>
              <Field label="Quantidade de etiquetas" req hint={`Até ${MAX_ETIQUETAS}; o valor inicial é o saldo do lote`}>
                <Input inputMode="numeric" value={quantidade} onChange={(e) => setQuantidade(digits(e.target.value))} aria-label="Quantidade de etiquetas" />
              </Field>
            </div>
          </div>
        )}
      </Modal>
      {imprimindo && <Impressao cfg={imprimindo.cfg} itens={imprimindo.itens} onFim={() => (setImprimindo(null), onClose())} />}
    </>
  );
}
