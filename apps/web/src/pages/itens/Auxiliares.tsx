import { useLinhasComId } from "../../lib/useLinhasComId";
import { CampoCEST } from "../../ui/CodigosOficiais";
import { acaoConflitoDeEdicao, useEditorVersionado, registroAtualizado } from "../../lib/versao-edicao";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { CurrencyCircleDollar, ListChecks, PencilSimple, Plus, Trash, X } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { contagemSelecionados, contagem } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { Empty, Field, Input, Modal, Select, Switch, Tabs, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { CamposExtras } from "../cadastros/Auxiliares";
import { RegrasFiscais } from "./ItemForm";
import { RegrasPreco } from "./RegrasPreco";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio } from "../../ui/ErroCarregar";
import { ItensTabs, MolduraItens, nomeGrupo, ORIGENS, PERM_VER_CUSTO, useGrades, useGrupos, useTabelas, useUnidades } from "./comum";
import { OQUE } from "../../lib/nomes-apoio";
import { useCustoOculto, useLojas } from "../../lib/listas-apoio";
import { apiNum, n2 } from "../../lib/numeros";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { errosDeCampos, temErrosDeCampo } from "../../lib/erro";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { SelectBusca } from "../../ui/SelectBusca";

type Aba = "tabelas" | "grupos" | "unidades" | "grades" | "extras";
const CabecaItensCel = lazy(() => import("./celular/TelaItensCel").then((m) => ({ default: m.CabecaItensCel })));

export function ItensAuxiliares() {
  const [aba, setAba] = useState<Aba>(() => (new URLSearchParams(location.search).get("aba") as Aba) || "tabelas");
  const celular = useModoUI() === "celular";
  const abas = (
    <Tabs
      className={celular ? "cel-partes" : "vertical"}
      value={aba}
      onChange={setAba}
      items={[
        { value: "tabelas", label: "Valores de venda" },
        { value: "grupos", label: "Grupos de produtos" },
        { value: "unidades", label: "Unidades" },
        { value: "grades", label: "Grades e variações" },
        { value: "extras", label: "Campos extras" },
      ]}
    />
  );
  return (
    <>
      {!celular && (
        <>
          <div className="page-head reveal">
            <div>
              <div className="eyebrow">Cadastros</div>
              <h1>Grupos, unidades e grades</h1>
            </div>
          </div>
          <ItensTabs />
        </>
      )}
      <MolduraItens
        celular={celular}
        cabeca={
          <Suspense fallback={null}>
            <CabecaItensCel titulo="Grupos, unidades e grades" abas={abas} />
          </Suspense>
        }
      >
      <div className={celular ? undefined : "aux-layout"}>
        {!celular && abas}
        <div>
          {aba === "tabelas" && <Tabelas />}
          {aba === "grupos" && <Grupos />}
          {aba === "unidades" && <Unidades />}
          {aba === "grades" && <Grades />}
          {aba === "extras" && (
            <CamposExtras
              ENT={{ produto: "Produtos", servico: "Serviços" }}
              perm="itens.auxiliares"
              texto="Campos exclusivos da sua empresa em produtos e serviços. Também são usados como filtros na lista (ex.: Marca, Modelo)."
              exemplo="Ex.: Marca, Modelo, Validade, Duração do serviço."
            />
          )}
        </div>
      </div>
      </MolduraItens>
    </>
  );
}

/** Helpers de salvar com erros por campo. */
function useSalvar() {
  const qc = useQueryClient();
  const toast = useToast();
  const [erros, setErros] = useState<Record<string, string>>({});
  // UX-22c: os formulários daqui são modais; o erro é procurado na camada de cima
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const run = async (fn: () => Promise<unknown>, chaves: string[], ok: string, recarregar?: () => void) => {
    setErros({});
    try {
      await fn();
      for (const k of chaves) qc.invalidateQueries({ queryKey: [k] });
      toast(ok);
      return true;
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e, recarregar);
        if (acao && recarregar) toast(e.message, "erro", acao);
        else {
          setErros(errosDeCampos(e));
          if (!temErrosDeCampo(e)) toast(e.message, "erro", acao);
          else irParaErro();
        }
      } else toast("Não foi possível salvar.", "erro");
      return false;
    }
  };
  return { erros, setErros, run };
}

function Rodape({ onCancel, onSave, label = "Salvar" }: { onCancel: () => void; onSave: () => void; label?: string }) {
  return (
    <>
      <button className="btn ghost" onClick={onCancel}>
        Cancelar
      </button>
      <button className="btn primary" onClick={onSave}>
        {label}
      </button>
    </>
  );
}

// ---------- Valores de venda ----------
function Tabelas() {
  const can = useCan();
  const custoOculto = useCustoOculto();
  const verCustos = can(PERM_VER_CUSTO) && !custoOculto;
  const lojas = useLojas();
  const tabelas = useTabelas();
  const { confirm, node } = useConfirm();
  const { erros, run } = useSalvar();
  const [edit, setEdit] = useState<(Schemas["TabelaPrecoInput"] & { id?: string }) | null>(null);
  const aberto = useRef<typeof edit>(null);
  const abrir = (t: Schemas["TabelaPreco"]) => {
    const inicial = { id: t.id, versao: t.atualizado_em, nome: t.nome, lucro_pct: t.lucro_pct == null ? undefined : n2(t.lucro_pct), forma_utilizacao: t.forma_utilizacao, padrao: t.padrao, ativo: t.ativo, lojas: t.lojas };
    aberto.current = inicial;
    setEdit(inicial);
  };
  useEffect(() => {
    if (!edit?.id || edit !== aberto.current) return;
    const atual = tabelas.data?.find((t) => t.id === edit.id);
    if (atual && atual.atualizado_em !== edit.versao) abrir(atual);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reabre só quando a lista chega com versão nova; edit não pode disparar
  }, [tabelas.data]);
  const [ajuste, setAjuste] = useState(false);
  const [regras, setRegras] = useState<Schemas["TabelaPreco"] | null>(null);
  const salvar = async () => {
    if (!edit) return;
    const body = {
      ...edit,
      lucro_pct: edit.lucro_pct === undefined ? undefined : apiNum(edit.lucro_pct) || "0",
      valor_fixo: edit.base === "fixo" ? apiNum(edit.valor_fixo ?? "") : undefined,
    };
    delete (body as { id?: string }).id;
    const ok = await run(
      () => (edit.id ? api.call(api.client.PUT("/tabelas-preco/{id}", { params: { path: { id: edit.id } }, body })) : api.call(api.client.POST("/tabelas-preco", { body }))),
      ["tabelas-preco", "produtos"],
      "Valor de venda salvo",
    );
    if (ok) setEdit(null);
  };
  return (
    <div className="fsec">
      <header>
        <h2>Valores de venda</h2>
        <p>Um mesmo produto pode ter vários valores de venda, como atacado e varejo. A margem é a sugestão para novos produtos.</p>
        <div className="hbtn" style={{ display: "flex", gap: 8 }}>
          {can("itens.produtos.editar") && (
            <button className="btn ghost" onClick={() => setAjuste(true)}>
              <CurrencyCircleDollar className="ic" />
              Ajustar em massa
            </button>
          )}
          {can("itens.auxiliares.criar") && (
            <button className="btn" onClick={() => setEdit({ nome: "", base: verCustos ? "custo" : "valor_atual", lucro_pct: "30", forma_utilizacao: "ilimitada", padrao: false, lojas: (lojas.data ?? []).map((l) => l.id) })}>
              <Plus className="ic" />
              Novo valor de venda
            </button>
          )}
        </div>
      </header>
      {!edit && <ErroApoio consultas={[[lojas, OQUE.lojas]]} />}
      <CorpoDaLista q={tabelas} oque="os valores de venda">
        <TabelaResponsiva rotulo="Valores de venda" semEnvoltorioDesktop className="table-wrap"><table>
          <thead>
            <tr>
              <th>Nome</th>
              <th className="r">Margem sugerida</th>
              <th className="r">Média de lucro</th>
              <th>Lojas</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {(tabelas.data ?? []).map((t) => (
              <tr key={t.id}>
                <td>
                  {t.nome} {t.padrao && <span className="status s-ok">Padrão</span>} {!t.ativo && <span className="status s-draft">Inativa</span>}
                </td>
                <td className="r num">{t.lucro_pct != null ? n2(t.lucro_pct) + "%" : "—"}</td>
                <td className="r num muted">{t.media_lucro != null ? n2(t.media_lucro) + "%" : "—"}</td>
                <td className="muted">{t.lojas.length === (lojas.data ?? []).length ? "Todas" : t.lojas.map((l) => lojas.data?.find((x) => x.id === l)?.nome).join(", ")}</td>
                <td className="r">
                  <button className="icon-btn" aria-label={`Regras de preço de ${t.nome}`} title="Regras de preço (vigência, quantidade mínima)" onClick={() => setRegras(t)}>
                    <ListChecks className="ic" />
                  </button>
                  {can("itens.auxiliares.editar") && t.pode_alterar && (
                    <button className="icon-btn" aria-label={`Editar ${t.nome}`} onClick={() => abrir(t)}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {can("itens.auxiliares.excluir") && t.pode_alterar && !t.padrao && (
                    <button
                      className="icon-btn rm"
                      aria-label={`Excluir ${t.nome}`}
                      onClick={async () => {
                        if (!(await confirm(`Excluir “${t.nome}”?`, "Os preços dos produtos nesta tabela são excluídos.", "Excluir", true))) return;
                        await run(() => api.call(api.client.DELETE("/tabelas-preco/{id}", { params: { path: { id: t.id } } })), ["tabelas-preco", "produtos"], "Tabela excluída");
                      }}
                    >
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <RegrasPreco tabela={regras} onClose={() => setRegras(null)} />
      <Modal open={!!edit} onClose={() => setEdit(null)} title={edit?.id ? "Editar valor de venda" : "Novo valor de venda"} footer={<Rodape onCancel={() => setEdit(null)} onSave={salvar} />}>
        {edit && (
          <>
          <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
          <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
            <Field label="Nome" req error={erros.nome}>
              <Input autoFocus value={edit.nome} onChange={(e) => setEdit({ ...edit, nome: e.target.value })} placeholder="Atacado" />
            </Field>
            {verCustos && (
              <Field label="Lucro sugerido (%)" req error={erros.lucro_pct}>
                <Input className="num" inputMode="decimal" value={edit.lucro_pct ?? ""} onChange={(e) => setEdit({ ...edit, lucro_pct: e.target.value })} />
              </Field>
            )}
            {!edit.id && (
              <Field label="Base dos preços iniciais" error={erros.base}>
                <Select
                  value={edit.base}
                  onChange={(e) => setEdit({ ...edit, base: e.target.value as Schemas["TabelaPrecoInput"]["base"] })}
                  options={[
                    ...(verCustos ? [{ value: "custo", label: "Custo com margem sugerida" }] : []),
                    { value: "valor_atual", label: "Preço de venda da tabela padrão" },
                    { value: "fixo", label: "Valor fixo" },
                  ]}
                />
              </Field>
            )}
            {edit.base === "fixo" && (
              <Field label="Valor fixo" req error={erros.valor_fixo}>
                <Input className="num" inputMode="decimal" value={edit.valor_fixo ?? ""} onChange={(e) => setEdit({ ...edit, valor_fixo: e.target.value })} />
              </Field>
            )}
            <Field label="Forma de utilização" hint={edit.forma_utilizacao === "regras" ? "Aplica-se apenas quando uma regra de preço indicar (ex.: cliente atacadista)" : "Pode ser usada em qualquer venda"}>
              <Select
                value={edit.forma_utilizacao}
                onChange={(e) => setEdit({ ...edit, forma_utilizacao: e.target.value as never })}
                options={[
                  { value: "ilimitada", label: "Ilimitada" },
                  { value: "regras", label: "Apenas por regras" },
                ]}
              />
            </Field>
            <div className="f">
              <span>Tabela padrão</span>
              <Switch checked={!!edit.padrao} onChange={(v) => setEdit({ ...edit, padrao: v })} label="Tabela padrão" />
              {erros.padrao && <small className="err">{erros.padrao}</small>}
            </div>
            <div className="f s2">
              <span>Lojas</span>
              <div className="grades">
                {(lojas.data ?? []).map((l) => {
                  const on = edit.lojas.includes(l.id);
                  return (
                    <button type="button" key={l.id} className={`chip ${on ? "on" : ""}`} onClick={() => setEdit({ ...edit, lojas: on ? edit.lojas.filter((x) => x !== l.id) : [...edit.lojas, l.id] })}>
                      {l.nome}
                    </button>
                  );
                })}
              </div>
              {erros.lojas && <small className="err">{erros.lojas}</small>}
            </div>
          </div>
          </>
        )}
      </Modal>
      <AjustarPrecosModal open={ajuste} onClose={() => setAjuste(false)} />
      {node}
    </div>
  );
}

/** Ajuste de preços em massa (usado na lista de produtos e nos valores de venda). */
export function AjustarPrecosModal({ open, onClose, ids }: { open: boolean; onClose: () => void; ids?: string[] }) {
  const tabelas = useTabelas();
  const grupos = useGrupos();
  const { erros, run } = useSalvar();
  const custoOculto = useCustoOculto(); // a margem sobre o custo entregaria o custo nos preços
  const [f, setF] = useState({ tabela_id: "", base: "valor_atual" as "valor_atual" | "custo", percentual: "", grupo_id: "", arredondar: false });
  const tabela = f.tabela_id || tabelas.data?.find((t) => t.padrao)?.id || "";
  const aplicar = async () => {
    const ok = await run(
      () =>
        api.call(
          api.client.POST("/tabelas-preco/ajustar", {
            body: { tabela_id: tabela, base: f.base, percentual: apiNum(f.percentual) || "", grupo_id: f.grupo_id || undefined, ids: ids?.length ? ids : undefined, arredondar: f.arredondar },
          }),
        ),
      ["produtos", "tabelas-preco"],
      "Preços ajustados",
    );
    if (ok) onClose();
  };
  return (
    <Modal open={open} onClose={onClose} title="Ajustar valores em massa" footer={<Rodape onCancel={onClose} onSave={aplicar} label="Aplicar ajuste" />}>
      <ErroApoio consultas={[[tabelas, OQUE.tabelas], [grupos, OQUE.grupos]]} />
      <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
        <Field label="Tabela de preço">
          <Select value={tabela} onChange={(e) => setF({ ...f, tabela_id: e.target.value })} options={(tabelas.data ?? []).map((t) => ({ value: t.id, label: t.nome }))} />
        </Field>
        <Field label="Produtos">
          {ids?.length ? (
            <Input value={contagemSelecionados(ids.length)} disabled />
          ) : (
            <SelectBusca value={f.grupo_id} onChange={(e) => setF({ ...f, grupo_id: e.target.value })} placeholder="Todos os produtos" options={(grupos.data ?? []).map((g) => ({ value: g.id, label: `Grupo ${nomeGrupo(g)}` }))} />
          )}
        </Field>
        <Field label="Tipo de ajuste">
          <Select
            value={f.base}
            onChange={(e) => setF({ ...f, base: e.target.value as never })}
            options={[
              { value: "valor_atual", label: "Aumentar/reduzir o preço atual em %" },
              ...(custoOculto ? [] : [{ value: "custo", label: "Aplicar margem sobre o custo" }]),
            ]}
          />
        </Field>
        <Field label={f.base === "custo" ? "Margem (%)" : "Percentual (%)"} req error={erros.percentual} hint={f.base === "valor_atual" ? "Use negativo para reduzir. Ex.: -5" : "Ex.: 35 = custo + 35%"}>
          <Input className="num" inputMode="decimal" value={f.percentual} onChange={(e) => setF({ ...f, percentual: e.target.value })} autoFocus />
        </Field>
        <label className="f s2" style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
          <Switch checked={f.arredondar} onChange={(v) => setF({ ...f, arredondar: v })} label="Arredondar" />
          <span>Terminar os preços em ,90</span>
        </label>
      </div>
      {erros._ && <p className="err">{erros._}</p>}
    </Modal>
  );
}

/** Ajustar produtos em massa (ITM-21): só os campos preenchidos mudam; preço e custo ficam no reajuste de preços. */
export function AjustarProdutosModal({ open, onClose, ids, aoFeito }: { open: boolean; onClose: () => void; ids: string[]; aoFeito?: () => void }) {
  const unidades = useUnidades();
  const { erros, run } = useSalvar();
  const vazio = { unidade_id: "", ncm: "", cest: "", origem: "", movimenta_estoque: "", emite_nota: "", vendido_separado: "" };
  const [f, setF] = useState(vazio);
  useReiniciarAoTrocar(open, () => {
    if (open) setF(vazio);
  });
  const tri = (v: string) => (v === "" ? undefined : v === "sim");
  const algum = Object.values(f).some((v) => v.trim() !== "");
  const aplicar = async () => {
    const ok = await run(
      () =>
        api.call(
          api.client.POST("/produtos/acoes-em-massa", {
            body: {
              ids,
              acao: "ajustar",
              unidade_id: f.unidade_id || undefined,
              ncm: f.ncm.trim() || undefined,
              cest: f.cest.trim() || undefined,
              origem: f.origem === "" ? undefined : Number(f.origem),
              movimenta_estoque: tri(f.movimenta_estoque),
              emite_nota: tri(f.emite_nota),
              vendido_separado: tri(f.vendido_separado),
            },
          }),
        ),
      ["produtos"],
      `${ids.length} ${ids.length === 1 ? "produto ajustado" : "produtos ajustados"}`,
    );
    if (ok) (onClose(), aoFeito?.());
  };
  const simNao = [
    { value: "sim", label: "Sim" },
    { value: "nao", label: "Não" },
  ];
  const marcador = (campo: "movimenta_estoque" | "emite_nota" | "vendido_separado", label: string, hint?: string) => (
    <Field label={label} error={erros[campo]} hint={hint}>
      <Select value={f[campo]} onChange={(e) => setF({ ...f, [campo]: e.target.value })} placeholder="Não alterar" options={simNao} />
    </Field>
  );
  return (
    <Modal open={open} onClose={onClose} title="Ajustar produtos em massa" footer={
      <>
        <button className="btn ghost" onClick={onClose}>Cancelar</button>
        <button className="btn primary" onClick={aplicar} disabled={!algum || !ids.length}>Aplicar em {ids.length} {ids.length === 1 ? "produto" : "produtos"}</button>
      </>
    }>
      <p className="muted" style={{ marginTop: 0 }}>
        {ids.length} {ids.length === 1 ? "produto selecionado" : "produtos selecionados"}. Apenas os campos preenchidos são alterados; as variações acompanham o produto. Preço e custo são ajustados em «Ajustar preços em massa».
      </p>
      <ErroApoio consultas={[[unidades, OQUE.unidades]]} />
      <div className="fgrid" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))" }}>
        <Field label="Unidade de venda" error={erros.unidade_id}>
          <Select value={f.unidade_id} onChange={(e) => setF({ ...f, unidade_id: e.target.value })} placeholder="Não alterar" options={(unidades.data ?? []).map((u) => ({ value: u.id, label: `${u.nome} (${u.sigla})` }))} />
        </Field>
        <Field label="Origem da mercadoria" error={erros.origem}>
          <Select value={f.origem} onChange={(e) => setF({ ...f, origem: e.target.value })} placeholder="Não alterar" options={ORIGENS.map((o, i) => ({ value: String(i), label: o }))} />
        </Field>
        <Field label="NCM" error={erros.ncm} hint="8 números">
          <Input className="mono" inputMode="numeric" value={f.ncm} onChange={(e) => setF({ ...f, ncm: e.target.value })} placeholder="Não alterar" />
        </Field>
        <Field label="CEST" error={erros.cest} hint="7 números" como="div">
          <CampoCEST ncm={f.ncm} onEscolher={(cest) => setF({ ...f, cest })}>
            <Input className="mono" inputMode="numeric" value={f.cest} onChange={(e) => setF({ ...f, cest: e.target.value })} placeholder="Não alterar" aria-label="CEST" />
          </CampoCEST>
        </Field>
        {marcador("movimenta_estoque", "Movimenta estoque", "Recusado em produto com saldo ou com variações")}
        {marcador("emite_nota", "Emite nota fiscal")}
        {marcador("vendido_separado", "Vendido separado")}
      </div>
      {erros._ && <p className="err">{erros._}</p>}
      {erros.acao && <p className="err">{erros.acao}</p>}
    </Modal>
  );
}

// ---------- Grupos ----------
function grupoParaEditor(g: Schemas["GrupoProduto"]): { id?: string; versao?: string; nome: string; pai_id: string; slug: string; regras_fiscais: Schemas["RegraFiscal"][] } {
  return { id: g.id, versao: g.atualizado_em, nome: g.nome, pai_id: g.pai_id ?? "", slug: g.slug, regras_fiscais: g.regras_fiscais };
}

function Grupos() {
  const can = useCan();
  const grupos = useGrupos();
  const { confirm, node } = useConfirm();
  const { erros, run } = useSalvar();
  const { edit, setEdit, alterar } = useEditorVersionado(grupos.data, grupoParaEditor);
  const salvar = async () => {
    if (!edit) return;
    const body = { nome: edit.nome, pai_id: edit.pai_id || undefined, slug: edit.slug || undefined, regras_fiscais: edit.regras_fiscais };
    const ok = await run(
      () => edit.id
        ? api.call(api.client.PUT("/grupos-produtos/{id}", { params: { path: { id: edit.id } }, body: { ...body, versao: edit.versao } }))
        : api.call(api.client.POST("/grupos-produtos", { body })),
      ["grupos-produtos", "produtos"],
      "Grupo salvo",
      async () => {
        const registro = await registroAtualizado(grupos, edit.id);
        if (registro === undefined) return;
        setEdit(registro ? grupoParaEditor(registro) : null);
      },
    );
    if (ok) setEdit(null);
  };
  return (
    <div className="fsec">
      <header>
        <h2>Grupos de produtos</h2>
        <p>Organizam a lista e os relatórios. Subgrupos ficam dentro de um grupo pai; as regras fiscais do grupo aplicam-se aos produtos sem regra própria.</p>
        {can("itens.auxiliares.criar") && (
          <button className="btn hbtn" onClick={() => setEdit({ nome: "", pai_id: "", slug: "", regras_fiscais: [] })}>
            <Plus className="ic" />
            Novo grupo
          </button>
        )}
      </header>
      <CorpoDaLista q={grupos} oque={OQUE.grupos} vazio={(grupos.data ?? []).length === 0 ? <Empty title="Nenhum grupo" text="Ex.: Bebidas, Mercearia, Limpeza › Amaciantes." /> : null}>
        <TabelaResponsiva rotulo="Grupos de produtos" semEnvoltorioDesktop className="table-wrap"><table>
          <thead>
            <tr>
              <th>Nome</th>
              <th>URL na loja virtual</th>
              <th className="r">Produtos</th>
              <th>Regras fiscais</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {(grupos.data ?? []).map((g) => (
              <tr key={g.id}>
                <td style={{ paddingLeft: g.pai_id ? 28 : undefined }}>{g.pai_id ? <span className="muted">↳ {g.nome}</span> : <b style={{ fontWeight: 500 }}>{g.nome}</b>}</td>
                <td className="mono muted">/{g.slug}</td>
                <td className="r num">{g.itens}</td>
                <td className="muted">{g.regras_fiscais.length ? g.regras_fiscais.map((r) => r.grupo_tributacao).join(", ") : "—"}</td>
                <td className="r">
                  {can("itens.auxiliares.editar") && (
                    <button className="icon-btn" aria-label={`Editar ${g.nome}`} onClick={() => setEdit(grupoParaEditor(g))}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {can("itens.auxiliares.excluir") && (
                    <button
                      className="icon-btn rm"
                      aria-label={`Excluir ${g.nome}`}
                      onClick={async () => {
                        if (!(await confirm(`Excluir o grupo “${g.nome}”?`, "Os produtos do grupo ficam sem grupo e os subgrupos sobem um nível.", "Excluir", true))) return;
                        await run(() => api.call(api.client.DELETE("/grupos-produtos/{id}", { params: { path: { id: g.id } } })), ["grupos-produtos", "produtos"], "Grupo excluído");
                      }}
                    >
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <Modal open={!!edit} onClose={() => setEdit(null)} title={edit?.id ? "Editar grupo" : "Novo grupo"} wide footer={<Rodape onCancel={() => setEdit(null)} onSave={salvar} label="Salvar grupo" />}>
        {edit && (
          <>
            <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr 1fr" }}>
              <Field label="Nome" req error={erros.nome}>
                <Input autoFocus value={edit.nome} onChange={(e) => alterar({ ...edit, nome: e.target.value })} />
              </Field>
              <Field label="Grupo pai" error={erros.pai_id}>
                <Select value={edit.pai_id} onChange={(e) => alterar({ ...edit, pai_id: e.target.value })} placeholder="Nenhum" options={(grupos.data ?? []).filter((g) => g.id !== edit.id && !g.pai_id).map((g) => ({ value: g.id, label: g.nome }))} />
              </Field>
              <Field label="URL na loja virtual" hint="Vazio = gerada pelo nome">
                <Input className="mono" value={edit.slug} onChange={(e) => alterar({ ...edit, slug: e.target.value })} />
              </Field>
            </div>
            <h3 style={{ margin: "16px 0 8px", fontSize: 13.5 }}>Regras fiscais do grupo</h3>
            <p className="muted small" style={{ marginTop: 0 }}>
              Têm prioridade sobre o NCM no cálculo dos impostos dos produtos do grupo que não têm regra própria.
            </p>
            <RegrasFiscais nome="Regras fiscais do grupo" regras={edit.regras_fiscais} onChange={(r) => alterar({ ...edit, regras_fiscais: r })} erros={erros} />
          </>
        )}
      </Modal>
      {node}
    </div>
  );
}

// ---------- Unidades ----------
function unidadeParaEditor(u: Schemas["Unidade"]): { id?: string; versao?: string; nome: string; sigla: string; padrao: boolean } {
  return { id: u.id, versao: u.atualizado_em, nome: u.nome, sigla: u.sigla, padrao: u.padrao };
}

function Unidades() {
  const can = useCan();
  const unidades = useUnidades();
  const { confirm, node } = useConfirm();
  const { erros, run } = useSalvar();
  const { edit, setEdit, alterar } = useEditorVersionado(unidades.data, unidadeParaEditor);
  const salvar = async () => {
    if (!edit) return;
    const body = { nome: edit.nome, sigla: edit.sigla, padrao: edit.padrao };
    const ok = await run(
      () => edit.id
        ? api.call(api.client.PUT("/unidades/{id}", { params: { path: { id: edit.id } }, body: { ...body, versao: edit.versao } }))
        : api.call(api.client.POST("/unidades", { body })),
      ["unidades"],
      "Unidade salva",
      async () => {
        const registro = await registroAtualizado(unidades, edit.id);
        if (registro === undefined) return;
        setEdit(registro ? unidadeParaEditor(registro) : null);
      },
    );
    if (ok) setEdit(null);
  };
  return (
    <div className="fsec">
      <header>
        <h2>Unidades</h2>
        <p>Unidades de venda e de compra. A unidade padrão já vem marcada no novo produto.</p>
        {can("itens.auxiliares.criar") && (
          <button className="btn hbtn" onClick={() => setEdit({ nome: "", sigla: "", padrao: false })}>
            <Plus className="ic" />
            Nova unidade
          </button>
        )}
      </header>
      <CorpoDaLista q={unidades} oque={OQUE.unidades}>
        <TabelaResponsiva rotulo="Unidades" semEnvoltorioDesktop className="table-wrap"><table>
          <thead>
            <tr>
              <th>Nome</th>
              <th>Sigla</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {(unidades.data ?? []).map((u) => (
              <tr key={u.id}>
                <td>
                  {u.nome} {u.padrao && <span className="status s-ok">Padrão</span>}
                </td>
                <td className="mono">{u.sigla}</td>
                <td className="r">
                  {can("itens.auxiliares.editar") && (
                    <button className="icon-btn" aria-label={`Editar ${u.nome}`} onClick={() => setEdit(unidadeParaEditor(u))}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {can("itens.auxiliares.excluir") && (
                    <button
                      className="icon-btn rm"
                      aria-label={`Excluir ${u.nome}`}
                      onClick={async () => {
                        if (!(await confirm(`Excluir a unidade “${u.nome}”?`, "Só é possível se nenhum item usar esta unidade.", "Excluir", true))) return;
                        await run(() => api.call(api.client.DELETE("/unidades/{id}", { params: { path: { id: u.id } } })), ["unidades"], "Unidade excluída");
                      }}
                    >
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <Modal open={!!edit} onClose={() => setEdit(null)} title={edit?.id ? "Editar unidade" : "Nova unidade"} footer={<Rodape onCancel={() => setEdit(null)} onSave={salvar} />}>
        {edit && (
          <div className="fgrid" style={{ gridTemplateColumns: "2fr 1fr" }}>
            <Field label="Nome" req error={erros.nome}>
              <Input autoFocus value={edit.nome} onChange={(e) => alterar({ ...edit, nome: e.target.value })} placeholder="Caixa com 12" />
            </Field>
            <Field label="Sigla" req error={erros.sigla}>
              <Input className="mono" value={edit.sigla} maxLength={6} onChange={(e) => alterar({ ...edit, sigla: e.target.value.toUpperCase() })} placeholder="CX12" />
            </Field>
            <label className="f s2" style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
              <Switch checked={!!edit.padrao} onChange={(v) => alterar({ ...edit, padrao: v })} label="Unidade padrão" />
              <span>Unidade padrão dos novos produtos</span>
            </label>
          </div>
        )}
      </Modal>
      {node}
    </div>
  );
}

// ---------- Grades ----------
function gradeParaEditor(g: Schemas["Grade"]): { id?: string; versao?: string; nome: string; valores: string[] } {
  return { id: g.id, versao: g.atualizado_em, nome: g.nome, valores: [...g.valores] };
}

function Grades() {
  const idsValores = useLinhasComId();
  const can = useCan();
  const grades = useGrades();
  const { confirm, node } = useConfirm();
  const { erros, run } = useSalvar();
  const [sel, setSel] = useState<Set<string>>(new Set());
  const { edit, setEdit, alterar } = useEditorVersionado(grades.data, gradeParaEditor);
  const salvar = async () => {
    if (!edit) return;
    const body = { nome: edit.nome, valores: edit.valores.filter((v) => v.trim()) };
    const ok = await run(
      () => edit.id
        ? api.call(api.client.PUT("/grades/{id}", { params: { path: { id: edit.id } }, body: { ...body, versao: edit.versao } }))
        : api.call(api.client.POST("/grades", { body })),
      ["grades"],
      "Grade salva",
      async () => {
        const registro = await registroAtualizado(grades, edit.id);
        if (registro === undefined) return;
        setEdit(registro ? gradeParaEditor(registro) : null);
      },
    );
    if (ok) setEdit(null);
  };
  return (
    <div className="fsec">
      <header>
        <h2>Grades e variações</h2>
        <p>Características que variam no mesmo produto: tamanho, cor, sabor, voltagem… Cada combinação gera um item com código e estoque próprios.</p>
        <div className="hbtn" style={{ display: "flex", gap: 8 }}>
          {can("itens.auxiliares.excluir") && sel.size > 0 && (
            <button
              className="btn ghost"
              onClick={async () => {
                if (!(await confirm(`Excluir ${contagem(sel.size, "grade", "grades")}?`, "Os produtos já criados com estas variações não são alterados.", "Excluir", true))) return;
                if (await run(() => api.call(api.client.POST("/grades/excluir", { body: { ids: [...sel] } })), ["grades"], "Grades excluídas")) setSel(new Set());
              }}
            >
              <Trash className="ic" />
              Excluir {sel.size}
            </button>
          )}
          {can("itens.auxiliares.criar") && (
            <button className="btn" onClick={() => setEdit({ nome: "", valores: [""] })}>
              <Plus className="ic" />
              Nova grade
            </button>
          )}
        </div>
      </header>
      <CorpoDaLista q={grades} oque={OQUE.grades} vazio={(grades.data ?? []).length === 0 ? <Empty title="Nenhuma grade" text="Ex.: Tamanho (P, M, G), Cor (Azul, Verde), Sabor (Coco, Limão)." /> : null}>
        <TabelaResponsiva rotulo="Grades e variações" semEnvoltorioDesktop className="table-wrap"><table>
          <thead>
            <tr>
              <ThAcoes style={{ width: 40 }} rotulo="Selecionar" />
              <th>Nome</th>
              <th>Variações</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {(grades.data ?? []).map((g) => (
              <tr key={g.id}>
                <td>
                  <input type="checkbox" aria-label={`Selecionar ${g.nome}`} checked={sel.has(g.id)} onChange={() => setSel((s) => { const n = new Set(s); if (!n.delete(g.id)) n.add(g.id); return n; })} />
                </td>
                <td>{g.nome}</td>
                <td>
                  <div className="grades">
                    {g.valores.map((v) => (
                      <span key={v} className="grade-chip">
                        {v}
                      </span>
                    ))}
                  </div>
                </td>
                <td className="r">
                  {can("itens.auxiliares.editar") && (
                    <button className="icon-btn" aria-label={`Editar ${g.nome}`} onClick={() => setEdit(gradeParaEditor(g))}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <Modal open={!!edit} onClose={() => setEdit(null)} title={edit?.id ? "Editar grade" : "Nova grade"} footer={<Rodape onCancel={() => setEdit(null)} onSave={salvar} label="Salvar grade" />}>
        {edit && (
          <>
            <Field label="Nome da grade" req error={erros.nome} hint="A característica que varia: Cor, Tamanho, Sabor">
              <Input autoFocus value={edit.nome} onChange={(e) => alterar({ ...edit, nome: e.target.value })} />
            </Field>
            <div className="f" style={{ marginTop: 12 }}>
              <span>Variações</span>
              {edit.valores.map((v, i) => (
                <div key={idsValores.chave(i)} style={{ display: "flex", gap: 6, marginBottom: 6 }}>
                  <input
                    value={v}
                    aria-label={`Variação ${i + 1}`}
                    placeholder={`Variação ${i + 1}`}
                    onChange={(e) => alterar({ ...edit, valores: edit.valores.map((x, j) => (j === i ? e.target.value : x)) })}
                    onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), alterar({ ...edit, valores: [...edit.valores, ""] }))}
                  />
                  {edit.valores.length > 1 && (
                    <button type="button" className="icon-btn" aria-label="Remover variação" onClick={() => alterar({ ...edit, valores: idsValores.remover(edit.valores, i) })}>
                      <X className="ic" />
                    </button>
                  )}
                </div>
              ))}
              {erros.valores && <small className="err">{erros.valores}</small>}
              <button type="button" className="btn ghost" onClick={() => alterar({ ...edit, valores: [...edit.valores, ""] })}>
                <Plus className="ic" />
                Adicionar variação
              </button>
            </div>
          </>
        )}
      </Modal>
      {node}
    </div>
  );
}
