import { useLinhasComId } from "../../lib/useLinhasComId";
import { msgErroSimples, errosDeCampos, temErrosDeCampo, msgErroLeitura } from "../../lib/erro";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useState } from "react";
import { EstadoDaTela, useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela } from "../../lib/estado-da-tela";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { useFecharComPergunta } from "../../ui/celular/useFecharComPergunta";
import { useModoUI } from "../../shell/modo-ui";
import { brl, dataBR, digits, contagem } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { Paginacao } from "../../ui/Paginacao";
import { TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, Tabs, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroOpcoes } from "../../ui/ErroCarregar";
import { BuscaItem } from "../estoque/comum";
import { CelulaProduto, LinhaProduto } from "../../ui/LinhaProduto";
import { quantidadeEditavel, useGrupos } from "./comum";
import { OQUE } from "../../lib/nomes-apoio";
import { useLojas } from "../../lib/listas-apoio";
import { apiNum, parseNum } from "../../lib/numeros";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { ComMicrofone } from "../../ui/Microfone";
import { SelectBusca } from "../../ui/SelectBusca";

// OE-22 / LX-10: promoções e cupons que APLICAM o preço no pedido (Rafael, 16/11/2026). Não são as promoções de e-mail do Marketing.
type Promocao = Schemas["Promocao"];
type Cupom = Schemas["Cupom"];
type FormPromo = Omit<Schemas["PromocaoInput"], "alvos" | "lojas"> & { id?: string; alvos: { item_id?: string; grupo_id?: string; nome: string; quantidade: string; /** só para a linha mostrar */ foto_id?: string | null }[]; lojas: string[]; versaoLinha?: string };
type FormCupom = Schemas["CupomInput"] & { id?: string };

export const TIPOS = [
  { value: "percentual", label: "Desconto em %" },
  { value: "preco_fixo", label: "Preço fixo (R$ por unidade)" },
  { value: "leve_n_pague_m", label: "Leve N, pague M" },
  { value: "combo", label: "Combo (preço fechado)" },
];
const ESCOPOS = [
  { value: "item", label: "Produtos selecionados" },
  { value: "grupo", label: "Grupos de produtos" },
  { value: "pedido", label: "O pedido todo" },
];
export const SITUACOES = [
  { value: "vigente", label: "Vigentes" },
  { value: "agendada", label: "Agendadas" },
  { value: "encerrada", label: "Encerradas" },
  { value: "inativa", label: "Inativas" },
];
const COLUNAS_PROMO: ColunaResponsiva[] = [
  { id: "nome", label: "Promoção", prioridade: 1, principal: true },
  { id: "faz", label: "Efeito", prioridade: 1 },
  { id: "vale", label: "Vale para", prioridade: 2 },
  { id: "vig", label: "Vigência", prioridade: 1 },
  { id: "prio", label: "Prioridade", prioridade: 3 },
  { id: "sit", label: "Situação", prioridade: 1 },
  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
];
const COLUNAS_CUPOM: ColunaResponsiva[] = [
  { id: "cod", label: "Código", prioridade: 1, principal: true },
  { id: "desc", label: "Desconto", prioridade: 1 },
  { id: "min", label: "Mínimo", prioridade: 3 },
  { id: "usos", label: "Usos", prioridade: 1 },
  { id: "val", label: "Validade", prioridade: 2 },
  { id: "sit", label: "Situação", prioridade: 1 },
  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
];

const vigencia = (i?: string, f?: string) => (i || f ? `${i ? dataBR(i) : "…"} a ${f ? dataBR(f) : "…"}` : "Sempre");
export const SELO: Record<string, string> = { vigente: "s-ok", agendada: "s-draft", agendado: "s-draft", encerrada: "s-draft", encerrado: "s-draft", esgotado: "s-draft", inativa: "s-draft", inativo: "s-draft" };
export const NOME_SIT: Record<string, string> = { vigente: "Vigente", agendada: "Agendada", agendado: "Agendado", encerrada: "Encerrada", encerrado: "Encerrado", esgotado: "Esgotado", inativa: "Inativa", inativo: "Inativo" };

const PromocoesCelular = lazy(() => import("./celular/PromocoesCelular"));

type Aba = "promocoes" | "cupons" | "simular";

const EXPLICACAO = "Aplicam o preço ao pedido automaticamente: primeiro o preço da tabela, depois a promoção de maior prioridade e, por último, o cupom. O desconto é rateado nos itens e aparece separado do desconto manual. Não são as promoções por e-mail.";

export function Promocoes() {
  const [aba, setAba] = useState<Aba>("promocoes");
  const celular = useModoUI() === "celular";
  const abas = (
    <Tabs
      className={celular ? "cel-partes" : "reveal"}
      value={aba}
      onChange={setAba}
      items={[
        { value: "promocoes", label: "Promoções" },
        { value: "cupons", label: "Cupons" },
        { value: "simular", label: "Valor resultante" },
      ]}
    />
  );
  return (
    <>
      {!celular && (
        <div className="page-head reveal">
          <div>
            <div className="eyebrow">Marketing</div>
            <h1>Promoções e cupons</h1>
          </div>
        </div>
      )}
      {!celular && abas}
      {!celular && (
        <p className="muted" style={{ margin: "12px 0" }}>
          {EXPLICACAO}
        </p>
      )}
      {/* o estado é de cada aba, como antes: trocar de aba recomeça; girar o aparelho não */}
      <EstadoDaTela key={aba}>
        {celular ? (
          <Suspense fallback={<Spinner />}>
            <PromocoesCelular aba={aba} abas={abas} explicacao={EXPLICACAO} />
          </Suspense>
        ) : aba === "promocoes" ? (
          <ListaPromocoes />
        ) : aba === "cupons" ? (
          <ListaCupons />
        ) : (
          <Simulador />
        )}
      </EstadoDaTela>
    </>
  );
}

/**
 * No celular, fechar a janela com alteração pergunta antes de descartar, também pelo «voltar» do aparelho: com «Continuar editando»
 * a janela segue aberta no mesmo endereço (`useFecharComPergunta`, o das folhas com quantidades digitadas).
 */
function useFecharFormulario(form: unknown, fechar: () => void) {
  const celular = useModoUI() === "celular";
  const [base, setBase] = useEstadoDaTela("promo-base", "");
  const guarda = useFecharComPergunta(celular && !!form && JSON.stringify(form) !== base, fechar);
  return { marcar: (inicial: unknown) => setBase(JSON.stringify(inicial)), guarda };
}

function erroDe(e: unknown, toast: (m: string, t?: "erro") => void, set: (x: Record<string, string>) => void) {
  if (e instanceof ApiError) {
    set(errosDeCampos(e));
    if (!temErrosDeCampo(e)) toast(e.message, "erro");
  } else toast("Não foi possível salvar.", "erro");
}

// ---------- Promoções ----------

export function usePromocoes() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [q, setQ] = useEstadoDaTela("promo-q", "");
  const [situacao, setSituacao] = useEstadoDaTela("promo-situacao", "");
  const [tipo, setTipo] = useEstadoDaTela("promo-tipo", "");
  const [pagina, setPagina] = useEstadoDaTela("promo-pagina", 1);
  const [form, setForm] = useEstadoDaTela<FormPromo | null>("promo-form", null);
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("promo-erros", {});
  const irParaErro = useIrParaErro();
  // acima das vistas: o reenvio depois de a resposta se perder usa a mesma chave e não cria outra promoção
  const intencao = useIntencaoDaTela("promocao");
  const grupos = useGrupos();
  // erro-silencioso: o erro aparece no formulário da promoção, desenhado fora do gancho
  const lojas = useLojas();
  const per = 20;
  // erro-silencioso: o erro aparece em CorpoPromocoes, nas duas vistas
  const lista = useQuery({
    queryKey: ["promocoes", q, situacao, tipo, pagina],
    placeholderData: keepPreviousData,
    queryFn: () => api.call(api.client.GET("/promocoes", { params: { query: { q: q || undefined, situacao: (situacao || undefined) as "vigente", tipo: (tipo || undefined) as "combo", page: pagina, per_page: per } } })),
  });
  const editar = can("itens.promocoes.editar");
  const janela = useFecharFormulario(form, () => setForm(null));
  const iniciar = (inicial: FormPromo) => (setErros({}), janela.marcar(inicial), setForm(inicial));
  const novo = () => iniciar({ nome: "", tipo: "percentual", escopo: "item", valor: "", qtd_minima: "", valor_minimo: "", inicio: "", fim: "", prioridade: 0, destaque: false, ativo: true, alvos: [], lojas: [] });
  const abrir = (p: Promocao) => {
    iniciar({
      id: p.id, versaoLinha: p.atualizado_em, nome: p.nome, tipo: p.tipo, escopo: p.escopo, valor: Number(p.valor) ? p.valor : "", leve_n: p.leve_n, pague_m: p.pague_m,
      qtd_minima: Number(p.qtd_minima) ? quantidadeEditavel(p.qtd_minima) : "", valor_minimo: Number(p.valor_minimo) ? p.valor_minimo : "", inicio: p.inicio ?? "", fim: p.fim ?? "", prioridade: p.prioridade, destaque: p.destaque, ativo: p.ativo,
      alvos: p.alvos.map((a) => ({ item_id: a.item_id ?? undefined, grupo_id: a.grupo_id ?? undefined, nome: a.item_nome || a.grupo_nome || "", quantidade: a.quantidade, foto_id: a.foto_id })), lojas: p.lojas,
    });
  };
  const salvar = async () => {
    if (!form) return;
    const body: Schemas["PromocaoInput"] = {
      nome: form.nome, tipo: form.tipo, escopo: form.tipo === "combo" ? "item" : form.escopo, valor: form.valor ? apiNum(String(form.valor)) : undefined,
      leve_n: form.tipo === "leve_n_pague_m" ? form.leve_n : undefined, pague_m: form.tipo === "leve_n_pague_m" ? form.pague_m : undefined,
      qtd_minima: form.qtd_minima ? apiNum(String(form.qtd_minima)) : undefined, valor_minimo: form.valor_minimo ? apiNum(String(form.valor_minimo)) : undefined,
      inicio: form.inicio || undefined, fim: form.fim || undefined, prioridade: form.prioridade, destaque: form.destaque, ativo: form.ativo,
      alvos: form.escopo === "pedido" && form.tipo !== "combo" ? [] : form.alvos.map((a) => ({ item_id: a.item_id, grupo_id: a.grupo_id, quantidade: form.tipo === "combo" ? apiNum(a.quantidade || "1") : undefined })),
      lojas: form.lojas, versao: form.versaoLinha,
    };
    try {
      if (form.id) await api.call(api.client.PUT("/promocoes/{id}", { params: { path: { id: form.id } }, body }));
      else await intencao(body, (chave) => api.call(api.client.POST("/promocoes", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      qc.invalidateQueries({ queryKey: ["promocoes"] });
      toast("Promoção salva");
      setForm(null);
    } catch (e) {
      erroDe(e, toast, setErros);
      irParaErro();
    }
  };
  // ROB-85 e CEL-09B: nem o duplo clique nem o aparelho girado durante o envio mandam dois pedidos
  const { executar, ocupado } = useAcaoUnicaDaTela("promocao", salvar);
  const excluir = async (p: Promocao) => {
    if (!(await confirm("Excluir a promoção?", "Pedidos já registrados não são alterados.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/promocoes/{id}", { params: { path: { id: p.id } } }));
      qc.invalidateQueries({ queryKey: ["promocoes"] });
      toast("Promoção excluída");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const valePara = (p: Promocao) => (p.escopo === "pedido" ? "O pedido todo" : p.escopo === "grupo" ? `Grupos: ${p.alvos.map((a) => a.grupo_nome).join(", ")}` : <span className="promo-vale">{p.alvos.map((a) => <CelulaProduto key={a.item_id} foto={a.foto_id}>{p.tipo === "combo" ? `${a.item_nome} (quantidade ${a.quantidade})` : a.item_nome}</CelulaProduto>)}</span>);
  const alvoCampo = () => {
    if (!form || form.escopo === "pedido") return null;
    const combo = form.tipo === "combo";
    return (
      <div className="f s2">
        <span>{form.escopo === "grupo" ? "Grupos de produtos" : combo ? "Produtos do combo" : "Produtos"}</span>
        {erros.alvos && <small className="err">{erros.alvos}</small>}
        {form.alvos.map((a, i) => {
          const qtdCombo = combo && (
            <input className="cell num" style={{ width: 70 }} inputMode="decimal" value={a.quantidade} aria-label={`Quantidade de ${a.nome} no combo`} onChange={(e) => setForm({ ...form, alvos: form.alvos.map((x, j) => (j === i ? { ...x, quantidade: e.target.value } : x)) })} />
          );
          const tirar = (
            <button type="button" className="btn sm" aria-label={`Remover ${a.nome}`} onClick={() => setForm({ ...form, alvos: form.alvos.filter((_, j) => j !== i) })}>
              Remover
            </button>
          );
          return a.item_id ? (
            <LinhaProduto como="div" key={a.item_id} foto={a.foto_id} nome={a.nome} colunas={[qtdCombo && { titulo: "Quantidade", valor: qtdCombo }]} controle={tirar} data-testid="promo-alvo" />
          ) : (
            <div className="inline-pick" key={a.grupo_id} style={{ marginBottom: 6 }}>
              <span style={{ flex: 1 }}>{a.nome}</span>
              {qtdCombo}
              {tirar}
            </div>
          );
        })}
        {form.escopo === "grupo" ? (
          <>
            <SelectBusca value="" placeholder="Adicionar grupo" aria-label="Adicionar grupo à promoção" onChange={(e) => { const g = (grupos.data ?? []).find((x) => x.id === e.target.value); if (g && !form.alvos.some((a) => a.grupo_id === g.id)) setForm({ ...form, alvos: [...form.alvos, { grupo_id: g.id, nome: g.nome, quantidade: "1" }] }); }} options={(grupos.data ?? []).map((g) => ({ value: g.id, label: g.nome }))} />
            <ErroOpcoes q={grupos} oque={OQUE.grupos} />
          </>
        ) : (
          <BuscaItem uso="venda" placeholder="Buscar produto por nome ou código" onPick={(s) => !form.alvos.some((a) => a.item_id === s.id) && setForm({ ...form, alvos: [...form.alvos, { item_id: s.id, nome: s.nome, quantidade: "1", foto_id: s.foto_id }] })} />
        )}
      </div>
    );
  };
  return { editar, q, setQ, situacao, setSituacao, tipo, setTipo, pagina, setPagina, per, form, setForm, erros, lista, novo, abrir, executar, ocupado, excluir, valePara, alvoCampo, lojas, node, guarda: janela.guarda, podeCriar: can("itens.promocoes.criar"), podeExcluir: can("itens.promocoes.excluir") };
}

export type TelaPromocoes = ReturnType<typeof usePromocoes>;

/** A lista de promoções (tabela no computador, cartões no toque). */
export function CorpoPromocoes({ st }: { st: TelaPromocoes }) {
  const { editar, pagina, setPagina, per, lista, abrir, excluir, valePara, podeExcluir } = st;
  return (
    <>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as promoções"
        vazio={(lista.data?.items ?? []).length === 0 ? <Empty title="Nenhuma promoção" text="Crie uma promoção para aplicar o preço automaticamente no pedido, dentro da vigência." /> : null}
      >
        <>
          <TabelaResponsiva rotulo="Promoções" colunas={COLUNAS_PROMO} className="table-wrap">
            <table data-testid="lista-promocoes">
              <thead>
                <tr>
                  <th>Promoção</th>
                  <th>Efeito</th>
                  <th>Vale para</th>
                  <th>Vigência</th>
                  <th className="r">Prioridade</th>
                  <th>Situação</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {(lista.data?.items ?? []).map((p) => (
                  <tr key={p.id}>
                    <td data-label="Promoção">
                      <b>{p.nome}</b>
                      {p.destaque && <span className="status s-ok"> Ação da Semana</span>}
                    </td>
                    <td data-label="Efeito">{p.resumo}</td>
                    <td className="muted" data-label="Vale para">{valePara(p)}{p.lojas.length > 0 && ` · ${contagem(p.lojas.length, "loja", "lojas")}`}</td>
                    <td className="muted" data-label="Vigência">{vigencia(p.inicio, p.fim)}</td>
                    <td className="r num" data-label="Prioridade">{p.prioridade}</td>
                    <td data-label="Situação"><span className={`status ${SELO[p.situacao]}`}>{NOME_SIT[p.situacao]}</span></td>
                    <td className="r">
                      {editar && p.pode_alterar && (
                        <button className="icon-btn" aria-label={`Editar ${p.nome}`} onClick={() => abrir(p)}>
                          <PencilSimple className="ic" />
                        </button>
                      )}
                      {podeExcluir && p.pode_alterar && (
                        <button className="icon-btn rm" aria-label={`Excluir ${p.nome}`} onClick={() => excluir(p)}>
                          <Trash className="ic" />
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          <Paginacao pagina={pagina} total={lista.data?.total ?? 0} tamanho={per} paginar={setPagina} />
        </>
      </CorpoDaLista>
    </>
  );
}

function ListaPromocoes() {
  const st = usePromocoes();
  const { q, setQ, situacao, setSituacao, tipo, setTipo, setPagina, novo, node, podeCriar } = st;
  return (
    <>
      {node}
      <div className="filtros reveal" style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "end", marginBottom: 12 }}>
        <Field como="div" label="Buscar">
          <ComMicrofone aoTexto={(t) => (setQ(t), setPagina(1))}>
            <Input value={q} onChange={(e) => (setQ(e.target.value), setPagina(1))} placeholder="Nome da promoção" aria-label="Buscar promoção" />
          </ComMicrofone>
        </Field>
        <Field label="Situação">
          <Select value={situacao} placeholder="Todas" onChange={(e) => (setSituacao(e.target.value), setPagina(1))} options={SITUACOES} aria-label="Situação da promoção" />
        </Field>
        <Field label="Tipo">
          <Select value={tipo} placeholder="Todos" onChange={(e) => (setTipo(e.target.value), setPagina(1))} options={TIPOS} aria-label="Tipo da promoção" />
        </Field>
        {podeCriar && (
          <button className="btn primary" onClick={novo} data-testid="nova-promocao">
            <Plus className="ic" />
            Nova promoção
          </button>
        )}
      </div>
      <CorpoPromocoes st={st} />
      <FormularioPromocao st={st} />
    </>
  );
}

export function FormularioPromocao({ st }: { st: TelaPromocoes }) {
  const { form, setForm, erros, executar, ocupado, alvoCampo, lojas, guarda } = st;
  return (
  <>
  <Modal
    open={!!form}
    onClose={guarda.pedir}
    wide
    title={form?.id ? "Editar promoção" : "Nova promoção"}
    footer={
      <>
        <button className="btn ghost" onClick={guarda.pedir}>Cancelar</button>
        <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>Salvar promoção</button>
      </>
    }
  >
    <span ref={guarda.ref} hidden />
    {form && (
      <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
        <Field label="Nome" req error={erros.nome} span={2}>
          <Input value={form.nome} onChange={(e) => setForm({ ...form, nome: e.target.value })} />
        </Field>
        <Field label="Tipo" req error={erros.tipo}>
          <Select value={form.tipo} onChange={(e) => setForm({ ...form, tipo: e.target.value as FormPromo["tipo"], escopo: e.target.value === "combo" ? "item" : form.escopo })} options={TIPOS} />
        </Field>
        {form.tipo !== "combo" && (
          <Field label="Vale para" req error={erros.escopo}>
            <Select value={form.escopo} onChange={(e) => setForm({ ...form, escopo: e.target.value as FormPromo["escopo"], alvos: [] })} options={ESCOPOS} />
          </Field>
        )}
        {form.tipo === "leve_n_pague_m" ? (
          <>
            <Field label="Leve (quantidade)" req error={erros.leve_n}>
              <Input className="num" inputMode="numeric" value={String(form.leve_n ?? "")} onChange={(e) => setForm({ ...form, leve_n: Number(digits(e.target.value)) || undefined })} />
            </Field>
            <Field label="Pague (quantidade)" req error={erros.pague_m} hint="Zero = brinde">
              <Input className="num" inputMode="numeric" value={String(form.pague_m ?? "")} onChange={(e) => setForm({ ...form, pague_m: e.target.value === "" ? undefined : Number(digits(e.target.value)) })} />
            </Field>
          </>
        ) : (
          <Field label={form.tipo === "percentual" ? "Desconto (%)" : form.tipo === "preco_fixo" ? "Preço por unidade (R$)" : "Preço do combo (R$)"} req error={erros.valor}>
            <Input className="num" inputMode="decimal" value={form.valor ?? ""} onChange={(e) => setForm({ ...form, valor: e.target.value })} />
          </Field>
        )}
        {alvoCampo()}
        {form.tipo !== "combo" && (
          <>
            <Field label="A partir de (quantidade)" error={erros.qtd_minima} hint="Por linha. Vazio = sem mínimo">
              <Input className="num" inputMode="decimal" value={form.qtd_minima ?? ""} onChange={(e) => setForm({ ...form, qtd_minima: e.target.value })} />
            </Field>
            <Field label="Valor mínimo (R$)" error={erros.valor_minimo} hint="As linhas da promoção precisam somar isto">
              <Input className="num" inputMode="decimal" value={form.valor_minimo ?? ""} onChange={(e) => setForm({ ...form, valor_minimo: e.target.value })} />
            </Field>
          </>
        )}
        <Field label="Início da vigência" error={erros.inicio}>
          <Input type="date" value={form.inicio ?? ""} onChange={(e) => setForm({ ...form, inicio: e.target.value })} />
        </Field>
        <Field label="Fim da vigência" error={erros.fim} hint="O último dia está incluído">
          <Input type="date" value={form.fim ?? ""} onChange={(e) => setForm({ ...form, fim: e.target.value })} />
        </Field>
        <Field label="Prioridade" error={erros.prioridade} hint="Prevalece a maior. Duas promoções com vigências sobrepostas não podem ter a mesma prioridade.">
          <Input className="num" inputMode="numeric" value={String(form.prioridade ?? 0)} onChange={(e) => setForm({ ...form, prioridade: Number(e.target.value.replace(/[^\d-]/g, "")) || 0 })} />
        </Field>
        <div className="f s2">
          <span>Lojas</span>
          <small className="muted">Nenhuma marcada = aplica-se a todas.</small>
          <div style={{ display: "flex", gap: 12, flexWrap: "wrap" }}>
            {(lojas.data ?? []).map((l) => (
              <label key={l.id} style={{ display: "flex", gap: 6, alignItems: "center", minHeight: 44 }}>
                <input type="checkbox" checked={form.lojas.includes(l.id)} onChange={(e) => setForm({ ...form, lojas: e.target.checked ? [...form.lojas, l.id] : form.lojas.filter((x) => x !== l.id) })} />
                {l.nome}
              </label>
            ))}
          </div>
          <ErroOpcoes q={lojas} oque={OQUE.lojas} />
        </div>
        <div className="f">
          <span>Ação da Semana</span>
          <Switch checked={!!form.destaque} onChange={(v) => setForm({ ...form, destaque: v })} label="Ação da Semana" />
        </div>
        <div className="f">
          <span>Promoção ativa</span>
          <Switch checked={form.ativo !== false} onChange={(v) => setForm({ ...form, ativo: v })} label="Promoção ativa" />
        </div>
        {erros._ && <small className="err s2">{erros._}</small>}
      </div>
    )}
  </Modal>
  {guarda.node}
  </>
  );
}

// ---------- Cupons ----------

export function useCupons() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [q, setQ] = useEstadoDaTela("cupom-q", "");
  const [situacao, setSituacao] = useEstadoDaTela("cupom-situacao", "");
  const [pagina, setPagina] = useEstadoDaTela("cupom-pagina", 1);
  const [form, setForm] = useEstadoDaTela<(FormCupom & { versaoLinha?: string }) | null>("cupom-form", null);
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("cupom-erros", {});
  const irParaErro = useIrParaErro();
  const intencao = useIntencaoDaTela("cupom");
  const per = 20;
  // erro-silencioso: o erro aparece em CorpoCupons, nas duas vistas
  const lista = useQuery({
    queryKey: ["cupons", q, situacao, pagina],
    placeholderData: keepPreviousData,
    queryFn: () => api.call(api.client.GET("/cupons", { params: { query: { q: q || undefined, situacao: (situacao || undefined) as "vigente", page: pagina, per_page: per } } })),
  });
  const janela = useFecharFormulario(form, () => setForm(null));
  const iniciar = (inicial: FormCupom & { versaoLinha?: string }) => (setErros({}), janela.marcar(inicial), setForm(inicial));
  const novo = () => iniciar({ codigo: "", tipo: "percentual", valor: "", valor_minimo: "", inicio: "", fim: "", ativo: true });
  const abrir = (c: Cupom) => iniciar({ id: c.id, versaoLinha: c.atualizado_em, codigo: c.codigo, descricao: c.descricao, tipo: c.tipo, valor: c.valor, valor_minimo: Number(c.valor_minimo) ? c.valor_minimo : "", limite_usos: c.limite_usos, inicio: c.inicio ?? "", fim: c.fim ?? "", ativo: c.ativo });
  const salvar = async () => {
    if (!form) return;
    const body: Schemas["CupomInput"] = { codigo: form.codigo, descricao: form.descricao || undefined, tipo: form.tipo, valor: apiNum(String(form.valor)), valor_minimo: form.valor_minimo ? apiNum(String(form.valor_minimo)) : undefined, limite_usos: form.limite_usos || undefined, inicio: form.inicio || undefined, fim: form.fim || undefined, ativo: form.ativo, versao: form.versaoLinha };
    try {
      if (form.id) await api.call(api.client.PUT("/cupons/{id}", { params: { path: { id: form.id } }, body }));
      else await intencao(body, (chave) => api.call(api.client.POST("/cupons", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      qc.invalidateQueries({ queryKey: ["cupons"] });
      toast("Cupom salvo");
      setForm(null);
    } catch (e) {
      erroDe(e, toast, setErros);
      irParaErro();
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela("cupom", salvar);
  const excluir = async (c: Cupom) => {
    if (!(await confirm("Excluir o cupom?", "Apenas cupons nunca utilizados podem ser excluídos.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/cupons/{id}", { params: { path: { id: c.id } } }));
      qc.invalidateQueries({ queryKey: ["cupons"] });
      toast("Cupom excluído");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  return { q, setQ, situacao, setSituacao, pagina, setPagina, per, form, setForm, erros, lista, novo, abrir, executar, ocupado, excluir, node, guarda: janela.guarda, podeCriar: can("itens.promocoes.criar"), podeEditar: can("itens.promocoes.editar"), podeExcluir: can("itens.promocoes.excluir") };
}

export type TelaCupons = ReturnType<typeof useCupons>;

/** A lista de cupons (tabela no computador, cartões no toque). */
export function CorpoCupons({ st }: { st: TelaCupons }) {
  const { pagina, setPagina, per, lista, abrir, excluir, podeEditar, podeExcluir } = st;
  return (
    <>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="os cupons"
        vazio={(lista.data?.items ?? []).length === 0 ? <Empty title="Nenhum cupom" text="Crie um cupom com código, validade e limite de usos." /> : null}
      >
        <>
          <TabelaResponsiva rotulo="Cupons" colunas={COLUNAS_CUPOM} className="table-wrap">
            <table data-testid="lista-cupons">
              <thead>
                <tr>
                  <th>Código</th>
                  <th>Desconto</th>
                  <th className="r">Mínimo</th>
                  <th className="r">Usos</th>
                  <th>Validade</th>
                  <th>Situação</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {(lista.data?.items ?? []).map((c) => (
                  <tr key={c.id}>
                    <td data-label="Código"><b>{c.codigo}</b>{c.descricao && <small className="muted"> · {c.descricao}</small>}</td>
                    <td className="num" data-label="Desconto">{c.tipo === "percentual" ? `${Number(c.valor)}%` : brl(c.valor)}</td>
                    <td className="r num" data-label="Mínimo">{Number(c.valor_minimo) ? brl(c.valor_minimo) : "—"}</td>
                    <td className="r num" data-label="Usos">{c.usos}{c.limite_usos ? ` / ${c.limite_usos}` : ""}</td>
                    <td className="muted" data-label="Validade">{vigencia(c.inicio, c.fim)}</td>
                    <td data-label="Situação"><span className={`status ${SELO[c.situacao]}`}>{NOME_SIT[c.situacao]}</span></td>
                    <td className="r">
                      {podeEditar && (
                        <button className="icon-btn" aria-label={`Editar cupom ${c.codigo}`} onClick={() => abrir(c)}>
                          <PencilSimple className="ic" />
                        </button>
                      )}
                      {podeExcluir && (
                        <button className="icon-btn rm" aria-label={`Excluir cupom ${c.codigo}`} onClick={() => excluir(c)}>
                          <Trash className="ic" />
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          <Paginacao pagina={pagina} total={lista.data?.total ?? 0} tamanho={per} paginar={setPagina} />
        </>
      </CorpoDaLista>
    </>
  );
}

function ListaCupons() {
  const st = useCupons();
  const { q, setQ, situacao, setSituacao, setPagina, novo, node, podeCriar } = st;
  return (
    <>
      {node}
      <div className="filtros reveal" style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "end", marginBottom: 12 }}>
        <Field como="div" label="Buscar">
          <ComMicrofone aoTexto={(t) => (setQ(t), setPagina(1))}>
            <Input value={q} onChange={(e) => (setQ(e.target.value), setPagina(1))} placeholder="Código ou descrição" aria-label="Buscar cupom" />
          </ComMicrofone>
        </Field>
        <Field label="Situação">
          <Select value={situacao} placeholder="Todas" onChange={(e) => (setSituacao(e.target.value), setPagina(1))} aria-label="Situação do cupom" options={[{ value: "vigente", label: "Vigentes" }, { value: "esgotado", label: "Esgotados" }, { value: "agendado", label: "Agendados" }, { value: "encerrado", label: "Encerrados" }, { value: "inativo", label: "Inativos" }]} />
        </Field>
        {podeCriar && (
          <button className="btn primary" onClick={novo} data-testid="novo-cupom">
            <Plus className="ic" />
            Novo cupom
          </button>
        )}
      </div>
      <CorpoCupons st={st} />
      <FormularioCupom st={st} />
    </>
  );
}

export function FormularioCupom({ st }: { st: TelaCupons }) {
  const { form, setForm, erros, executar, ocupado, guarda } = st;
  return (
  <>
  <Modal
    open={!!form}
    onClose={guarda.pedir}
    title={form?.id ? "Editar cupom" : "Novo cupom"}
    footer={
      <>
        <button className="btn ghost" onClick={guarda.pedir}>Cancelar</button>
        <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>Salvar cupom</button>
      </>
    }
  >
    <span ref={guarda.ref} hidden />
    {form && (
      <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
        <Field label="Código" req error={erros.codigo} hint="Letras, números, - e _">
          <Input value={form.codigo} onChange={(e) => setForm({ ...form, codigo: e.target.value.toUpperCase() })} autoCapitalize="characters" />
        </Field>
        <Field label="Descrição" error={erros.descricao}>
          <Input value={form.descricao ?? ""} onChange={(e) => setForm({ ...form, descricao: e.target.value })} />
        </Field>
        <Field label="Desconto em" req error={erros.tipo}>
          <Select value={form.tipo} onChange={(e) => setForm({ ...form, tipo: e.target.value as "valor" })} options={[{ value: "percentual", label: "Porcentagem (%)" }, { value: "valor", label: "Reais (R$)" }]} />
        </Field>
        <Field label={form.tipo === "percentual" ? "Desconto (%)" : "Desconto (R$)"} req error={erros.valor}>
          <Input className="num" inputMode="decimal" value={form.valor ?? ""} onChange={(e) => setForm({ ...form, valor: e.target.value })} />
        </Field>
        <Field label="Pedido mínimo (R$)" error={erros.valor_minimo} hint="Depois da promoção. Vazio = sem mínimo">
          <Input className="num" inputMode="decimal" value={form.valor_minimo ?? ""} onChange={(e) => setForm({ ...form, valor_minimo: e.target.value })} />
        </Field>
        <Field label="Limite de usos" error={erros.limite_usos} hint="Vazio = sem limite. Cada venda consome um uso">
          <Input className="num" inputMode="numeric" value={String(form.limite_usos ?? "")} onChange={(e) => setForm({ ...form, limite_usos: Number(digits(e.target.value)) || undefined })} />
        </Field>
        <Field label="Válido a partir de" error={erros.inicio}>
          <Input type="date" value={form.inicio ?? ""} onChange={(e) => setForm({ ...form, inicio: e.target.value })} />
        </Field>
        <Field label="Válido até" error={erros.fim} hint="O último dia está incluído">
          <Input type="date" value={form.fim ?? ""} onChange={(e) => setForm({ ...form, fim: e.target.value })} />
        </Field>
        <div className="f">
          <span>Cupom ativo</span>
          <Switch checked={form.ativo !== false} onChange={(v) => setForm({ ...form, ativo: v })} label="Cupom ativo" />
        </div>
        {erros._ && <small className="err s2">{erros._}</small>}
      </div>
    )}
  </Modal>
  {guarda.node}
  </>
  );
}

// ---------- Simulador «quanto fica» ----------

export function useSimulador() {
  const [linhas, setLinhas] = useEstadoDaTela<{ item_id: string; nome: string; quantidade: string; foto_id?: string | null }[]>("sim-linhas", []);
  const idsLinhas = useLinhasComId();
  const [cupom, setCupom] = useEstadoDaTela("sim-cupom", "");
  const [data, setData] = useEstadoDaTela("sim-data", "");
  // erro-silencioso: o erro aparece nas duas vistas do valor resultante
  const sim = useQuery({
    queryKey: ["promocoes", "simular", linhas, cupom, data],
    enabled: linhas.length > 0 && linhas.every((l) => parseNum(l.quantidade) > 0),
    retry: false,
    queryFn: () => api.call(api.client.POST("/promocoes/simular", { body: { itens: linhas.map((l) => ({ item_id: l.item_id, quantidade: apiNum(l.quantidade) })), cupom_codigo: cupom || undefined, data: data || undefined } })),
  });
  const r = sim.data;
  return { linhas, setLinhas, idsLinhas, cupom, setCupom, data, setData, sim, r };
}

function Simulador() {
  const { linhas, setLinhas, idsLinhas, cupom, setCupom, data, setData, sim, r } = useSimulador();
  return (
    <div className="reveal" data-testid="simulador">
      <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
        <div className="f s2">
          <span>Produto</span>
          <BuscaItem uso="venda" placeholder="Buscar produto por nome ou código" onPick={(s) => setLinhas([...linhas, { item_id: s.id, nome: s.nome, quantidade: "1", foto_id: s.foto_id }])} />
        </div>
        <Field label="Cupom">
          <Input value={cupom} onChange={(e) => setCupom(e.target.value.toUpperCase())} aria-label="Cupom para simular" autoCapitalize="characters" />
        </Field>
        <Field label="Data" hint="Vazio = hoje">
          <Input type="date" value={data} onChange={(e) => setData(e.target.value)} aria-label="Data da simulação" />
        </Field>
      </div>
      {linhas.length === 0 ? (
        <Empty title="Selecione produtos" text="Veja o valor do pedido com as promoções vigentes e o cupom, sem salvar nada." />
      ) : (
        <TabelaResponsiva rotulo="Valor resultante" className="table-wrap">
          <table data-testid="simulador-linhas">
            <thead>
              <tr>
                <th>Produto</th>
                <th className="r">Quant.</th>
                <th className="r">Valor</th>
                <th className="r">Promoção</th>
                <th className="r">Cupom</th>
                <th className="r">Subtotal</th>
                <ThAcoes rotulo="Remover" />
              </tr>
            </thead>
            <tbody>
              {linhas.map((l, i) => {
                const x = r?.linhas[i];
                return (
                  <tr key={idsLinhas.chave(i)}>
                    <td data-label="Produto">
                      <b>{l.nome}</b>
                      {x?.origem && <small className="muted"> · {x.origem}</small>}
                    </td>
                    <td className="r" data-label="Quantidade">
                      <input className="cell num" inputMode="decimal" value={l.quantidade} aria-label={`Quantidade de ${l.nome}`} onChange={(e) => setLinhas(linhas.map((y, j) => (j === i ? { ...y, quantidade: e.target.value } : y)))} />
                    </td>
                    <td className="r num" data-label="Valor">{x ? brl(x.valor_unit) : "—"}</td>
                    <td className="r num" data-label="Promoção">{x ? brl(x.desconto_promocao) : "—"}</td>
                    <td className="r num" data-label="Cupom">{x ? brl(x.desconto_cupom) : "—"}</td>
                    <td className="r num" data-label="Subtotal">{x ? brl(x.subtotal) : "—"}</td>
                    <td>
                      <button className="icon-btn rm" aria-label={`Remover ${l.nome}`} onClick={() => setLinhas(idsLinhas.remover(linhas, i))}>
                        <Trash className="ic" />
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
      {sim.isError && <small className="err">{msgErroLeitura(sim.error, "Não foi possível simular.")}</small>}
      {r && (
        <div style={{ marginTop: 12 }} aria-live="polite">
          {r.cupom_erro && <p className="err" data-testid="simulador-cupom-erro">{r.cupom_erro}</p>}
          <p className="muted">
            Valor sem desconto {brl(r.total_cheio)} · promoções − {brl(r.total_promocao)} · cupom − {brl(r.total_cupom)}
          </p>
          <b className="num" style={{ fontSize: 20 }} data-testid="simulador-total">Valor final {brl(r.total)}</b>
        </div>
      )}
    </div>
  );
}
