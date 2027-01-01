// ALT-01: seção «Alternativos» da ficha do produto. Outros itens que podem ser vendidos no lugar quando falta saldo; a venda só sugere,
// nunca troca sozinha. Mesmo padrão da seção de embalagens (tabela que vira cartões no celular, modal para ligar e editar).
import type { Schemas } from "@nitrous/api-client";
import { ApiError } from "@nitrous/api-client";
import { ArrowsLeftRight, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { CampoEscolhido } from "../../ui/CampoEscolhido";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { Empty, Field, Input, Modal, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { BuscaItem } from "../estoque/comum";
import "./embalagens.css";
import { errosDeCampos, temErrosDeCampo } from "../../lib/erro";

type Alternativo = Schemas["Alternativo"];
type Ficha = Schemas["AlternativosItem"];
type Edit = { id?: string; alternativo_id: string; nome: string; bidirecional: boolean; observacao: string };

export function useAlternativos(itemId: string | undefined) {
  return useQuery({
    queryKey: ["alternativos", itemId],
    enabled: !!itemId,
    staleTime: 60_000,
    queryFn: () => api.call(api.client.GET("/produtos/{id}/alternativos", { params: { path: { id: itemId! } } })),
  });
}

export function SecaoAlternativos({ itemId, podeEditar, ocupado }: { itemId: string; podeEditar: boolean; ocupado: boolean }) {
  const q = useAlternativos(itemId);
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // acima das vistas: girar o aparelho não fecha a janela nem perde o que foi digitado nela
  const [edit, setEdit] = useEstadoDaTela<Edit | null>(`alt-edit:${itemId}`, null);
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`alt-erros:${itemId}`, {});
  const lista = q.data?.alternativos ?? [];

  const executar = async (fn: () => Promise<Ficha>, ok: string) => {
    setErros({});
    try {
      qc.setQueryData(["alternativos", itemId], await fn());
      toast(ok);
      return true;
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(errosDeCampos(e));
        if (!temErrosDeCampo(e)) toast(e.message, "erro");
      } else toast("Não foi possível salvar.", "erro");
      return false;
    }
  };
  const salvar = async () => {
    if (!edit) return;
    if (!edit.alternativo_id) return setErros({ alternativo_id: "Selecione o item substituto." });
    const body = { alternativo_id: edit.alternativo_id, bidirecional: edit.bidirecional, observacao: edit.observacao.trim() || undefined };
    const ok = await executar(
      () => (edit.id ? api.call(api.client.PUT("/produtos/{id}/alternativos/{alt_id}", { params: { path: { id: itemId, alt_id: edit.id } }, body })) : api.call(api.client.POST("/produtos/{id}/alternativos", { params: { path: { id: itemId } }, body }))),
      edit.id ? "Alternativo salvo." : "Alternativo adicionado.",
    );
    if (ok) setEdit(null);
  };
  // a trava fica na tela: girar o aparelho com o envio em andamento não libera o botão
  const { executar: salvarUmaVez, ocupado: salvando } = useAcaoUnicaDaTela(`alternativo:${itemId}`, salvar);
  const remover = async (a: Alternativo) => {
    if (!(await confirm("Remover o alternativo?", `Remover «${a.nome}» dos alternativos? A venda deixa de sugerir esse item.`, "Remover", true))) return;
    await executar(() => api.call(api.client.DELETE("/produtos/{id}/alternativos/{alt_id}", { params: { path: { id: itemId, alt_id: a.id } } })), "Alternativo removido.");
  };
  const set = <K extends keyof Edit>(k: K, v: Edit[K]) => setEdit((x) => (x ? { ...x, [k]: v } : x));

  return (
    <section className="fsec reveal" id="s-alt">
      <header>
        <h2>Alternativos</h2>
        <p>Itens substitutos quando houver falta de saldo. A venda apenas sugere: nunca substitui automaticamente nem impede a venda.</p>
      </header>
      <CorpoDaLista
        q={q}
        oque="os alternativos"
      >
        <>
          <div className="emb-barra">
            <b>Substitutos sugeridos</b>
            {podeEditar && (
              <button type="button" className="btn" onClick={() => (setErros({}), setEdit({ alternativo_id: "", nome: "", bidirecional: false, observacao: "" }))} disabled={ocupado} data-testid="alt-adicionar">
                <Plus className="ic" />
                Adicionar alternativo
              </button>
            )}
          </div>
          {lista.length === 0 ? (
            <Empty icon={<ArrowsLeftRight className="ic" />} title="Sem alternativos" text="Vincule um item similar (mesma fragrância, outro tamanho) para oferecê-lo na venda quando este ficar sem saldo." />
          ) : (
            <div className="table-wrap">
              <table aria-label="Alternativos" className="cartoes-cel emb-tabela">
                <thead>
                  <tr>
                    <th>Item</th>
                    <th>Código</th>
                    <th>Observação</th>
                    <th>Direção</th>
                    <th className="r">Preço de venda</th>
                    <ThAcoes />
                  </tr>
                </thead>
                <tbody>
                  {lista.map((a) => (
                    <tr key={a.id} data-testid="alt-linha">
                      <td data-label="Item">
                        <b>{a.nome}</b>
                        {!a.ativo && <span className="emb-tag"> inativo</span>}
                      </td>
                      <td data-label="Código" className="mono">
                        {a.codigo}
                      </td>
                      <td data-label="Observação">{a.observacao || <span className="muted">—</span>}</td>
                      <td data-label="Direção">{a.do_outro_lado ? <span className="emb-tag on">Definido no outro item</span> : a.bidirecional ? <span className="emb-tag on">Nas duas direções</span> : "Apenas deste para ele"}</td>
                      <td className="r" data-label="Preço de venda">
                        {brl(a.preco)}
                      </td>
                      <td className="emb-acoes" data-label="Ações">
                        {podeEditar && (
                          <>
                            <button type="button" className="icon-btn" onClick={() => (setErros({}), setEdit({ id: a.id, alternativo_id: a.alternativo_id, nome: a.nome, bidirecional: a.bidirecional, observacao: a.observacao }))} disabled={ocupado} aria-label={`Editar ${a.nome}`}>
                              <PencilSimple className="ic" />
                            </button>
                            <button type="button" className="icon-btn rm" onClick={() => remover(a)} disabled={ocupado} aria-label={`Remover ${a.nome}`}>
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
        </>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar alternativo" : "Novo alternativo"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={() => void salvarUmaVez()} disabled={salvando || ocupado} aria-busy={salvando} data-testid="alt-salvar">
              Salvar alternativo
            </button>
          </>
        }
      >
        {edit && (
          <div className="emb-form">
            {erros._ && <small className="err">{erros._}</small>}
            <Field como="div" label="Item alternativo" req error={erros.alternativo_id}>
              {edit.id ? (
                <Input value={edit.nome} readOnly aria-label="Item alternativo" />
              ) : edit.alternativo_id ? (
                <CampoEscolhido nome={edit.nome} campo="Item alternativo selecionado" textoBotao="Alterar" onLimpar={() => setEdit((x) => x && { ...x, alternativo_id: "", nome: "" })} />
              ) : (
                <BuscaItem tipo="produto" placeholder="Buscar item substituto" onPick={(s) => s.id !== itemId && setEdit((x) => x && { ...x, alternativo_id: s.id, nome: s.nome })} />
              )}
            </Field>
            <Field label="Observação" error={erros.observacao} hint="Aparece na venda ao lado da sugestão.">
              <Input value={edit.observacao} onChange={(e) => set("observacao", e.target.value)} maxLength={200} placeholder="Mesma fragrância, 500 ml" aria-label="Observação do alternativo" />
            </Field>
            <div className="toggles">
              <label>
                <input type="checkbox" checked={edit.bidirecional} onChange={(e) => set("bidirecional", e.target.checked)} />
                Aplica-se nas duas direções (este item também é alternativo do outro)
              </label>
            </div>
          </div>
        )}
      </Modal>
      {node}
    </section>
  );
}
