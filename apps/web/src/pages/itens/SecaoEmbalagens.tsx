// OE-10: seção «Embalagens» do cadastro do produto (design/embalagens-preview.html). Caixa, fardo e outros códigos de barras; o estoque
// fica sempre na unidade base. A embalagem padrão de compra é a «unidade de compra» do cadastro (OE-02): o servidor mantém as duas iguais.
import { ApiError } from "@nitrous/api-client";
import { ArrowsClockwise, Package, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { Empty, Field, Input, Modal, Select, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { useEmbalagens, type Embalagem, type EmbalagensItem } from "./embalagens";
import { apiNum, arred, n2, parseNum, qtd, quantidadeEditavel } from "../../lib/numeros";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import "./embalagens.css";
import { msgFixa, errosDeCampos, temErrosDeCampo } from "../../lib/erro";

/** Raiz da seção (`<section id="s-emb">`): o erro de fora do modal é procurado só aqui, não na página inteira. */
const RAIZ_SECAO = "#s-emb";
const USO = { compra: "Compra", venda: "Venda", ambos: "Compra e venda" } as const;
type Uso = keyof typeof USO;
type Edit = { id?: string; nome: string; sigla: string; fator: string; codigo_barras: string; preco_venda: string; uso: Uso; padrao_compra: boolean; padrao_venda: boolean };
const vazia = (): Edit => ({ nome: "", sigla: "", fator: "", codigo_barras: "", preco_venda: "", uso: "ambos", padrao_compra: false, padrao_venda: false });
const deEmb = (e: Embalagem): Edit => ({ id: e.id, nome: e.nome, sigla: e.sigla, fator: quantidadeEditavel(e.fator), codigo_barras: e.codigo_barras, preco_venda: e.preco_venda ? n2(e.preco_venda) : "", uso: e.uso as Uso, padrao_compra: e.padrao_compra, padrao_venda: e.padrao_venda });
const corpo = (e: Edit) => ({ nome: e.nome.trim(), sigla: e.sigla.trim(), fator: apiNum(e.fator), codigo_barras: e.codigo_barras.trim() || undefined, preco_venda: apiNum(e.preco_venda) || undefined, uso: e.uso, padrao_compra: e.padrao_compra, padrao_venda: e.padrao_venda });

export function SecaoEmbalagens({ itemId, unidadeSigla, codigoBarras, precoUnidade, podeEditar, ocupado, alterar, versao, aoMudarCompra }: { itemId: string; unidadeSigla: string; codigoBarras: string; precoUnidade: number; podeEditar: boolean; ocupado: boolean; alterar: (fn: () => Promise<void>) => Promise<boolean>; versao?: string; aoMudarCompra: (r: EmbalagensItem) => void }) {
  const q = useEmbalagens(itemId);
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // acima das vistas: girar o aparelho não fecha a janela nem perde o que foi digitado nela
  const [edit, setEdit] = useEstadoDaTela<Edit | null>(`emb-edit:${itemId}`, null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  // UX-22d: a seção grava sozinha (não pelo salvar do ItemForm, que tem o seu gancho): no modal, o erro é procurado nele;
  // fora dele (troca do padrão de compra ou de venda, remoção), só na própria seção, para um erro antigo do ItemForm
  // (acima na mesma página) não ganhar
  const irParaErro = useIrParaErro(undefined, edit ? RAIZ_CAMADA : RAIZ_SECAO);
  const base = unidadeSigla || "UN";
  const lista = q.data?.embalagens ?? [];

  const aplicar = (r: EmbalagensItem) => {
    qc.setQueryData(["embalagens", itemId], r);
    if (r.atualizado_em) aoMudarCompra(r);
  };
  const executar = async (fn: () => Promise<EmbalagensItem>, ok: string) => {
    setErros({});
    setSalvando(true);
    try {
      if (!(await alterar(async () => aplicar(await fn())))) return false;
      toast(ok);
      return true;
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(errosDeCampos(e));
        if (!temErrosDeCampo(e)) toast(e.message, "erro", acaoConflitoDeEdicao(e));
        else irParaErro();
      } else toast("Não foi possível salvar.", "erro");
      return false;
    } finally {
      setSalvando(false);
    }
  };
  const salvar = async () => {
    if (!edit) return;
    const ok = await executar(
      () => (edit.id ? api.call(api.client.PUT("/produtos/{id}/embalagens/{emb_id}", { params: { path: { id: itemId, emb_id: edit.id } }, body: { ...corpo(edit), versao } })) : api.call(api.client.POST("/produtos/{id}/embalagens", { params: { path: { id: itemId } }, body: { ...corpo(edit), versao } }))),
      edit.id ? "Embalagem salva." : "Embalagem adicionada.",
    );
    if (ok) setEdit(null);
  };
  const remover = async (e: Embalagem) => {
    if (!(await confirm("Remover a embalagem?", `Remover «${e.nome}»? As compras e vendas já realizadas mantêm a conversão aplicada.`, "Remover", true))) return;
    await executar(() => api.call(api.client.DELETE("/produtos/{id}/embalagens/{emb_id}", { params: { path: { id: itemId, emb_id: e.id }, query: { versao } } })), "Embalagem removida.");
  };
  /** Padrão de compra ou de venda: a embalagem escolhida toma o padrão; «unidade» tira o padrão de quem o tinha. */
  const trocarPadrao = async (tipo: "padrao_compra" | "padrao_venda", valor: string) => {
    const atual = lista.find((e) => e[tipo]);
    const alvo = valor ? lista.find((e) => e.id === valor) : undefined;
    if ((atual?.id ?? "") === valor) return;
    const embalagem = (alvo ?? atual)!;
    await executar(
      () => api.call(api.client.PUT("/produtos/{id}/embalagens/{emb_id}", { params: { path: { id: itemId, emb_id: embalagem.id } }, body: { ...corpo(deEmb(embalagem)), [tipo]: !!alvo, versao } })),
      "Padrão atualizado.",
    );
  };
  const gerarCodigo = async () => {
    try {
      const r = await api.call(api.client.POST("/itens/gerar-codigo", { params: { query: { tipo: "barras" } } }));
      setEdit((x) => (x ? { ...x, codigo_barras: r.codigo } : x));
    } catch (e) {
      toast(msgFixa(e, "Não foi possível gerar o código."), "erro");
    }
  };

  const doUso = (uso: "compra" | "venda") => lista.filter((e) => e.uso === "ambos" || e.uso === uso);
  const calculado = (fator: string) => brl(arred(precoUnidade * parseNum(fator)));
  const set = <K extends keyof Edit>(k: K, v: Edit[K]) => setEdit((x) => (x ? { ...x, [k]: v } : x));

  return (
    <section className="fsec reveal" id="s-emb">
      <header>
        <h2>Embalagens</h2>
        <p>
          O estoque é sempre mantido na unidade base ({base}). Caixas e fardos são convertidos apenas na compra, na venda, na leitura do código e na etiqueta. Cada código de barras pertence a um único produto.
        </p>
      </header>
      <CorpoDaLista q={q} oque="as embalagens">
        <>
          <div className="fgrid g4 emb-padroes">
            <Field label="Unidade de estoque (base)">
              <input value={base} readOnly aria-label="Unidade de estoque" />
            </Field>
            <Field label="Unidade padrão de compra" error={erros.padrao_compra}>
              <Select
                aria-label="Unidade padrão de compra"
                value={lista.find((e) => e.padrao_compra)?.id ?? ""}
                onChange={(ev) => trocarPadrao("padrao_compra", ev.target.value)}
                disabled={!podeEditar || ocupado}
                options={[{ value: "", label: `${base} · Unidade` }, ...doUso("compra").map((e) => ({ value: e.id, label: `${e.sigla} · ${e.nome}` }))]}
              />
            </Field>
            <Field label="Unidade padrão de venda" error={erros.padrao_venda}>
              <Select
                aria-label="Unidade padrão de venda"
                value={lista.find((e) => e.padrao_venda)?.id ?? ""}
                onChange={(ev) => trocarPadrao("padrao_venda", ev.target.value)}
                disabled={!podeEditar || ocupado}
                options={[{ value: "", label: `${base} · Unidade` }, ...doUso("venda").map((e) => ({ value: e.id, label: `${e.sigla} · ${e.nome}` }))]}
              />
            </Field>
          </div>
          <div className="emb-barra">
            <b>Embalagens e códigos de barras</b>
            {podeEditar && (
              <button type="button" className="btn" onClick={() => (setErros({}), setEdit(vazia()))} disabled={ocupado} data-testid="emb-adicionar">
                <Plus className="ic" />
                Adicionar embalagem
              </button>
            )}
          </div>
          {lista.length === 0 ? (
            <Empty icon={<Package className="ic" />} title="Só a unidade" text={`O produto é vendido e comprado em ${base}. Adicione caixa, fardo ou outro código de barras quando necessário.`} />
          ) : (
            <div className="table-wrap">
              <table aria-label="Embalagens" className="cartoes-cel emb-tabela">
                <thead>
                  <tr>
                    <th>Embalagem</th>
                    <th>Sigla</th>
                    <th>Código de barras</th>
                    <th className="r">Contém</th>
                    <th>Uso</th>
                    <th className="r">Preço de venda</th>
                    <ThAcoes />
                  </tr>
                </thead>
                <tbody>
                  <tr className="emb-base">
                    <td data-label="Embalagem">
                      <b>Unidade</b>
                    </td>
                    <td data-label="Sigla">{base}</td>
                    <td data-label="Código de barras" className="mono">
                      {codigoBarras || <span className="muted">SEM GTIN</span>}
                    </td>
                    <td className="r" data-label="Contém">
                      1 {base}
                    </td>
                    <td data-label="Uso">
                      <span className="emb-tag">Base</span>
                    </td>
                    <td className="r" data-label="Preço de venda">
                      {brl(precoUnidade)}
                    </td>
                    <td className="emb-nota muted">Código da unidade: aba Dados</td>
                  </tr>
                  {lista.map((e) => (
                    <tr key={e.id} data-testid="emb-linha">
                      <td data-label="Embalagem">
                        <b>{e.nome}</b>
                      </td>
                      <td data-label="Sigla">{e.sigla}</td>
                      <td data-label="Código de barras" className="mono">
                        {e.codigo_barras || <span className="muted">—</span>}
                      </td>
                      <td className="r" data-label="Contém">
                        {qtd(e.fator)} {base}
                      </td>
                      <td data-label="Uso">
                        {e.padrao_compra && <span className="emb-tag on">Padrão de compra</span>}
                        {e.padrao_venda && <span className="emb-tag on">Padrão de venda</span>}
                        {!e.padrao_compra && !e.padrao_venda && USO[e.uso as Uso]}
                        {(e.padrao_compra || e.padrao_venda) && <small className="muted"> {USO[e.uso as Uso]}</small>}
                      </td>
                      <td className="r" data-label="Preço de venda">
                        {e.preco_venda ? brl(e.preco_venda) : <span className="muted" title="Preço da unidade vezes a quantidade">{calculado(e.fator)}</span>}
                      </td>
                      <td className="emb-acoes" data-label="Ações">
                        {podeEditar && (
                          <>
                            <button type="button" className="icon-btn" onClick={() => (setErros({}), setEdit(deEmb(e)))} disabled={ocupado} aria-label={`Editar ${e.nome}`}>
                              <PencilSimple className="ic" />
                            </button>
                            <button type="button" className="icon-btn rm" onClick={() => remover(e)} disabled={ocupado} aria-label={`Remover ${e.nome}`}>
                              <Trash className="ic" />
                            </button>
                          </>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <p className="emb-rodape muted">Nenhum código pode se repetir entre produtos e embalagens da mesma empresa. A leitura de qualquer um deles localiza o produto.</p>
        </>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar embalagem" : "Nova embalagem"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={salvar} disabled={salvando || ocupado} data-testid="emb-salvar">
              Salvar embalagem
            </button>
          </>
        }
      >
        {edit && (
          <div className="emb-form">
            {erros._ && <small className="err">{erros._}</small>}
            <div className="fgrid g2">
              <Field label="Nome" req error={erros.nome}>
                <Input value={edit.nome} onChange={(e) => set("nome", e.target.value)} placeholder="Caixa com 24" autoFocus aria-label="Nome da embalagem" />
              </Field>
              <Field label="Sigla" req error={erros.sigla}>
                <Input value={edit.sigla} onChange={(e) => set("sigla", e.target.value)} placeholder="CX24" aria-label="Sigla da embalagem" />
              </Field>
              <Field label="Contém" req error={erros.fator} hint={`Quantidade de ${base} na embalagem`}>
                <div className="inbtn">
                  <Input className="num" inputMode="decimal" value={edit.fator} onChange={(e) => set("fator", e.target.value)} aria-label="Quantidade por embalagem" />
                  <span className="emb-suf">{base}</span>
                </div>
              </Field>
              <Field como="div" label="Código de barras" error={erros.codigo_barras} hint="EAN/GTIN ou código interno.">
                <div className="inbtn">
                  <Input className="mono" value={edit.codigo_barras} onChange={(e) => set("codigo_barras", e.target.value)} aria-label="Código de barras da embalagem" />
                  <button className="btn" type="button" onClick={gerarCodigo}>
                    <ArrowsClockwise className="ic" />
                    Gerar
                  </button>
                </div>
              </Field>
              <Field label="Preço de venda" error={erros.preco_venda} hint={`Em branco: calcula pelo preço da unidade vezes ${qtd(edit.fator || 1)}.`}>
                <div className="money">
                  <i>R$</i>
                  <Input className="num" inputMode="decimal" value={edit.preco_venda} onChange={(e) => set("preco_venda", e.target.value)} onBlur={(e) => e.target.value && set("preco_venda", n2(e.target.value))} aria-label="Preço de venda da embalagem" />
                </div>
              </Field>
              <Field label="Usar em" error={erros.uso}>
                <Select
                  aria-label="Usar em"
                  value={edit.uso}
                  onChange={(e) => { const u = e.target.value as Uso; setEdit((x) => x && { ...x, uso: u, padrao_compra: u === "venda" ? false : x.padrao_compra, padrao_venda: u === "compra" ? false : x.padrao_venda }); }}
                  options={[
                    { value: "ambos", label: USO.ambos },
                    { value: "compra", label: USO.compra },
                    { value: "venda", label: USO.venda },
                  ]}
                />
              </Field>
            </div>
            <div className="toggles">
              <label>
                <input type="checkbox" checked={edit.padrao_compra} disabled={edit.uso === "venda"} onChange={(e) => set("padrao_compra", e.target.checked)} />
                Padrão de compra
              </label>
              <label>
                <input type="checkbox" checked={edit.padrao_venda} disabled={edit.uso === "compra"} onChange={(e) => set("padrao_venda", e.target.checked)} />
                Padrão de venda
              </label>
            </div>
          </div>
        )}
      </Modal>
      {node}
    </section>
  );
}
