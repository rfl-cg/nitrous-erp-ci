import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { api, useMe } from "../../lib/session";
import { Field, Input, Modal, Spinner } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { dataBRd } from "./comum";
import { parseNum, qtd } from "../../lib/numeros";
import "./lotes.css";

// OE-26: lote e validade. Peças que as telas de entrada (compra, recebimento, ajuste), a ficha do produto, a venda e «A vencer» dividem.

export type LoteSaldo = Schemas["LoteSaldo"];

export const SITUACAO_LOTE: Record<string, { rotulo: string; classe: string }> = {
  vencido: { rotulo: "Vencido", classe: "s-cancel" },
  vence_logo: { rotulo: "Próximo do vencimento", classe: "s-wait" },
  ok: { rotulo: "Ok", classe: "s-ok" },
  sem_validade: { rotulo: "Sem validade", classe: "s-draft" },
};

/** «venceu há 67 dias», «vence hoje», «em 12 dias». */
export function prazoLote(dias: number | null | undefined): string {
  if (dias === null || dias === undefined) return "sem validade";
  if (dias < 0) return `venceu há ${-dias} ${dias === -1 ? "dia" : "dias"}`;
  if (dias === 0) return "vence hoje";
  return `em ${dias} ${dias === 1 ? "dia" : "dias"}`;
}

export function SeloLote({ situacao }: { situacao: string }) {
  const s = SITUACAO_LOTE[situacao] ?? SITUACAO_LOTE.ok;
  return <span className={`status ${s.classe}`}>{s.rotulo}</span>;
}

/** Os lotes com saldo de um produto na loja (a loja atual, se não vier outra). */
export function useLotesDoItem(itemId: string | undefined, lojaId?: string) {
  const me = useMe();
  const loja = lojaId || me.data?.loja_atual?.id;
  return useQuery({
    queryKey: ["lotes-item", itemId, loja],
    enabled: !!itemId && !!loja,
    queryFn: () => api.call(api.client.GET("/lotes-estoque", { params: { query: { item_id: itemId, loja_id: loja, per_page: 100 } } })),
  });
}

/** Saldo por lote de um produto (ficha e formulário do produto): do que vence primeiro ao que vence por último. */
export function SaldoPorLote({ itemId, lojaId, lojaNome, unidade }: { itemId: string; lojaId?: string; lojaNome?: string; unidade?: string }) {
  const q = useLotesDoItem(itemId, lojaId);
  if (q.isLoading) return <Spinner />;
  if (estadoDaLista(q, false) === "erro") return <ErroCarregar q={q} oque="os lotes" />;
  const lotes = q.data?.items ?? [];
  if (lotes.length === 0) return <p className="lote-vazio">Nenhum lote com saldo{lojaNome ? ` em ${lojaNome}` : ""}. A próxima entrada pede lote e validade.</p>;
  return (
    <div className="lote-lista" data-testid="saldo-por-lote">
      {lotes.map((l) => (
        <div className="lote-linha" key={l.id} data-testid="lote-linha">
          <div className="lote-id">
            <b className="mono">{l.codigo}</b>
            <small>{l.validade ? `vence ${dataBRd(l.validade)} · ${prazoLote(l.dias_para_vencer)}` : "sem validade"}</small>
          </div>
          <SeloLote situacao={l.situacao} />
          <b className="num lote-saldo">
            {qtd(l.saldo)} {unidade ?? l.unidade}
          </b>
        </div>
      ))}
    </div>
  );
}

// ---------- Entrada: lote, validade e fabricação ----------

export type LoteCampos = { lote: string; validade: string; fabricacao: string };
export const loteVazio = (): LoteCampos => ({ lote: "", validade: "", fabricacao: "" });

/** Os três campos da entrada de um produto que controla lote. `erros` traz as chaves do campo (`lote`, `validade`, `fabricacao`). */
export function CamposLote({ valor, onChange, erros = {}, obrigatorioValidade = true, nome, desabilitado }: { valor: LoteCampos; onChange: (v: LoteCampos) => void; erros?: Record<string, string>; obrigatorioValidade?: boolean; nome: string; desabilitado?: boolean }) {
  const set = (k: keyof LoteCampos, v: string) => onChange({ ...valor, [k]: v });
  return (
    <div className="lote-campos" data-testid="campos-lote">
      <Field label="Lote" req error={erros.lote} className="lote-f">
        <Input value={valor.lote} maxLength={40} onChange={(e) => set("lote", e.target.value)} aria-label={`Lote de ${nome}`} disabled={desabilitado} autoComplete="off" />
      </Field>
      <Field label="Validade" req={obrigatorioValidade} error={erros.validade} className="lote-f">
        <Input type="date" value={valor.validade} onChange={(e) => set("validade", e.target.value)} aria-label={`Validade do lote de ${nome}`} disabled={desabilitado} />
      </Field>
      <Field label="Fabricação" error={erros.fabricacao} className="lote-f">
        <Input type="date" value={valor.fabricacao} onChange={(e) => set("fabricacao", e.target.value)} aria-label={`Fabricação do lote de ${nome}`} disabled={desabilitado} />
      </Field>
    </div>
  );
}

// ---------- Saída: escolher o lote (venda, ajuste, perda) ----------

export type LoteEscolha = { lote_id: string; codigo: string; quantidade: string };

/** Resumo curto das escolhas: «L250128 (48) + L250311 (12)». */
export const resumoLotes = (ls: { codigo: string; quantidade: string }[]) => ls.map((l) => `${l.codigo} (${qtd(l.quantidade)})`).join(" + ");

/** Sugestão FEFO/FIFO para uma quantidade (alimenta a linha da venda e o modal de escolha). */
export function useSugestaoLotes(itemId: string | undefined, quantidade: string, ativo: boolean, uso: "venda" | "saida" = "venda", lojaId?: string) {
  const me = useMe();
  const loja = lojaId || me.data?.loja_atual?.id;
  const n = parseNum(quantidade) || 0;
  return useQuery({
    queryKey: ["lotes-sugestao", itemId, loja, n, uso],
    enabled: !!itemId && !!loja && ativo && n > 0,
    queryFn: () => api.call(api.client.GET("/lotes-estoque/sugestao", { params: { query: { item_id: itemId!, loja_id: loja, quantidade: String(n), uso } } })),
  });
}

/** OE-26: o lote da linha: o escolhido ou a sugestão do FEFO (ou FIFO) do produto; toque para escolher outro. */
export function LoteDaLinha({ l, travado, erro, abrir }: { l: { item_id: string; nome: string; quantidade: string; lotes?: LoteEscolha[] }; travado: boolean; erro?: string; abrir: () => void }) {
  const escolhido = !!l.lotes?.length;
  // erro-silencioso: só sugere o lote; sem a sugestão a linha diz «Lote: automático» e o servidor escolhe (FEFO/FIFO) ao gravar
  const sug = useSugestaoLotes(l.item_id, l.quantidade, !escolhido);
  const auto = (sug.data?.lotes ?? []).filter((x) => parseNum(x.sugerido) > 0).map((x) => ({ codigo: x.codigo, quantidade: x.sugerido }));
  const texto = escolhido ? resumoLotes(l.lotes!) : auto.length ? resumoLotes(auto) : "automático";
  return (
    <>
      <button type="button" className={`lote-chip ${erro || (!escolhido && sug.data?.aviso) ? "erro" : ""}`} onClick={abrir} disabled={travado} data-testid="lote-da-linha" aria-label={`Lote de ${l.nome}: ${texto}. Selecionar lote`}>
        Lote: {texto}
      </button>
      <span className="lote-nota">{erro ?? (escolhido ? "Selecionado por você." : sug.data?.aviso ? sug.data.aviso : auto.length > 1 ? `Sugerido por ${sug.data?.saida === "fifo" ? "FIFO" : "FEFO"}; sem saldo no primeiro, divide em ${auto.length} lotes.` : auto.length ? `Sugerido por ${sug.data?.saida === "fifo" ? "FIFO" : "FEFO"}. Toque para selecionar outro.` : "")}</span>
    </>
  );
}

/** Modal «Escolher lote»: a sugestão vem do FEFO (ou FIFO) do produto; dá para trocar e dividir a quantidade entre lotes. */
export function EscolherLote({
  open,
  onClose,
  itemId,
  nome,
  quantidade,
  inicial,
  uso = "venda",
  lojaId,
  onUsar,
}: {
  open: boolean;
  onClose: () => void;
  itemId: string;
  nome: string;
  quantidade: string;
  inicial?: LoteEscolha[];
  uso?: "venda" | "saida";
  /** loja de onde sai (transferência); sem ela, a loja atual */
  lojaId?: string;
  onUsar: (l: LoteEscolha[]) => void;
}) {
  const q = useSugestaoLotes(itemId, quantidade, open, uso, lojaId);
  const [qts, setQts] = useState<Record<string, string>>({});
  const total = parseNum(quantidade) || 0;
  const lotes = useMemo(() => q.data?.lotes ?? [], [q.data]);
  // cada abertura começa da escolha atual; sem ela, da sugestão
  useEffect(() => {
    if (!open || !q.data) return;
    const base: Record<string, string> = {};
    if (inicial && inicial.length) inicial.forEach((l) => (base[l.lote_id] = String(parseNum(l.quantidade))));
    else q.data.lotes.forEach((l) => (parseNum(l.sugerido) > 0 ? (base[l.id] = String(parseNum(l.sugerido))) : null));
    setQts(base);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- preenche só ao abrir ou ao chegar os lotes; inicial vem novo a cada render
  }, [open, q.data]);
  const soma = Object.values(qts).reduce((s, v) => s + (parseNum(v) || 0), 0);
  const estoura = lotes.some((l) => (parseNum(qts[l.id]) || 0) > parseNum(l.saldo));
  const fecha = Math.abs(soma - total) < 0.0005;
  const usar = () => {
    onUsar(
      lotes
        .filter((l) => (parseNum(qts[l.id]) || 0) > 0)
        .map((l) => ({ lote_id: l.id, codigo: l.codigo, quantidade: String(parseNum(qts[l.id])) })),
    );
    onClose();
  };
  const primeiro = lotes.find((l) => parseNum(l.sugerido) > 0)?.id;
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Selecionar lote"
      footer={
        <>
          <button className="btn" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={usar} disabled={!fecha || estoura || soma <= 0} data-testid="usar-lotes">
            Usar estes lotes
          </button>
        </>
      }
    >
      <div className="lote-escolha">
        <p className="lote-sub">
          {nome} · quantidade {qtd(total)}
        </p>
        <CorpoDaLista
          q={q}
          oque="os lotes"
          vazio={lotes.length === 0 ? <p className="lote-vazio">Este produto não tem lote com saldo nesta loja.</p> : null}
        >
          <div className="lote-lista">
            {lotes.map((l) => (
              <div className={`lote-opcao ${l.bloqueado ? "bloq" : ""}`} key={l.id} data-testid="lote-opcao">
                <div className="lote-id">
                  <b className="mono">{l.codigo}</b>
                  {l.id === primeiro && !inicial?.length && <span className="status s-ok">{q.data?.saida === "fifo" ? "FIFO" : "FEFO"}</span>}
                  {l.situacao === "vencido" && <span className="status s-cancel">Vencido</span>}
                  <small>
                    {l.validade ? `vence ${dataBRd(l.validade)} (${prazoLote(l.dias_para_vencer)})` : "sem validade"} · saldo {qtd(l.saldo)}
                    {l.bloqueado && " · bloqueado para venda"}
                  </small>
                </div>
                <input
                  className="cell num lote-qtd"
                  inputMode="decimal"
                  value={qts[l.id] ?? ""}
                  placeholder="0"
                  disabled={l.bloqueado}
                  onChange={(e) => setQts({ ...qts, [l.id]: e.target.value })}
                  aria-label={`Quantidade do lote ${l.codigo}`}
                />
              </div>
            ))}
          </div>
        </CorpoDaLista>
        <p className={`lote-soma ${fecha && !estoura ? "ok" : "erro"}`} data-testid="lote-soma">
          Soma dos lotes: <b className="num">{qtd(soma)}</b> de <b className="num">{qtd(total)}</b>.{estoura && " Algum lote tem menos que isso."}
        </p>
        {q.data?.aviso && <p className="lote-aviso">{q.data.aviso}</p>}
      </div>
    </Modal>
  );
}
