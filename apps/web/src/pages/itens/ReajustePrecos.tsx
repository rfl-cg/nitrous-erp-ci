import { CelulaProduto } from "../../ui/LinhaProduto";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ehStatus, msgErroSimples } from "../../lib/erro";
import { RodapePaginacao } from "../../ui/Paginacao";
import "./reajuste.css";
import { ArrowCounterClockwise, DownloadSimple, MagnifyingGlass, Plus, WarningCircle } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useState } from "react";
import { EstadoDaTela, useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela } from "../../lib/estado-da-tela";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { useModoUI } from "../../shell/modo-ui";
import { dataHoraBR, contagem, plural, digits } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Field, Input, Modal, Popover, Select, Spinner, Switch, Tabs, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { FornecedorBusca } from "../../ui/FornecedorFiltro";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { ItensTabs, nomeGrupo, PERM_VER_CUSTO, useExtras, useGrupos, useTabelas } from "./comum";
import { OQUE } from "../../lib/nomes-apoio";
import { useLojas } from "../../lib/listas-apoio";
import { apiNum, n2, virgula } from "../../lib/numeros";
import { SelectBusca } from "../../ui/SelectBusca";

/** PRC-01: reajuste de preços em massa. Prévia linha a linha antes de aplicar; histórico com «Desfazer o reajuste». */

type Previa = Schemas["PreviaReajuste"];
type Linha = Schemas["LinhaReajuste"];
type Corpo = { filtro: Schemas["FiltroReajuste"]; regra: Schemas["RegraReajuste"] };
type Resultado = Schemas["ResultadoReajuste"];

export const POR_PAGINA = 50;
const RESUMO_REGRA = (r: Schemas["RegraReajuste"]) => {
  const quanto = r.modo === "percentual" ? `${virgula(r.valor)}%` : `R$ ${n2(r.valor)}`;
  const onde = r.campos.map((c) => (c === "preco" ? "preço" : "custo")).join(" e ");
  const arred = r.arredondar && r.arredondar !== "nenhum" ? `, final ,${r.arredondar}` : "";
  return `${quanto} no ${onde}${arred}`;
};

export const num = (s?: string) => (s ? virgula(s) : "—");
export const pct = (s?: string) => (s ? `${Number(s) > 0 ? "+" : ""}${virgula(s)}%` : "—");

const ReajusteCelular = lazy(() => import("./celular/ReajusteCelular"));
const TelaItensCel = lazy(() => import("./celular/TelaItensCel"));

type Aba = "novo" | "historico";

export function ReajustePrecos() {
  const can = useCan();
  const celular = useModoUI() === "celular";
  const [aba, setAba] = useState<Aba>("novo");
  const pode = can("itens.produtos.editar");
  const semPermissao = <Empty title="Sem permissão" text="Reajustar preços exige a permissão de editar produtos." />;
  const abas = pode && (
    <Tabs
      className={celular ? "cel-partes" : "reveal"}
      value={aba}
      onChange={setAba}
      items={[
        { value: "novo", label: "Novo reajuste" },
        { value: "historico", label: "Histórico" },
      ]}
    />
  );
  return (
    <>
      {!celular && (
        <div className="page-head reveal">
          <div>
            <div className="eyebrow">Cadastros</div>
            <h1>Reajustar preços</h1>
          </div>
        </div>
      )}
      {!celular && <ItensTabs />}
      {!celular && abas}
      <div style={celular || !pode ? undefined : { marginTop: 16 }}>
        {/* o estado é de cada aba, como antes: trocar de aba recomeça; girar o aparelho não */}
        <EstadoDaTela key={aba}>
          {celular ? (
            <Suspense fallback={<Spinner />}>
              {pode && aba === "novo" ? (
                <ReajusteCelular abas={abas} irHistorico={() => setAba("historico")} />
              ) : (
                <TelaItensCel nome="reajuste-precos" titulo="Reajuste de preços" abas={abas}>
                  {pode ? <Historico /> : semPermissao}
                </TelaItensCel>
              )}
            </Suspense>
          ) : !pode ? (
            semPermissao
          ) : aba === "novo" ? (
            <Novo irHistorico={() => setAba("historico")} />
          ) : (
            <Historico />
          )}
        </EstadoDaTela>
      </div>
    </>
  );
}

// ---------- Novo reajuste ----------

/** Estado e ações do reajuste, iguais no computador e no celular (o que se digita sobrevive à troca de vista). */
export function useReajuste() {
  const can = useCan();
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  // erro-silencioso: o erro aparece nos campos do reajuste (ErroOpcoes), usados pelas duas vistas
  const grupos = useGrupos();
  // erro-silencioso: o erro aparece nos campos do reajuste (ErroOpcoes), usados pelas duas vistas
  const tabelas = useTabelas();
  // erro-silencioso: o erro aparece nos campos do reajuste (ErroOpcoes), usados pelas duas vistas
  const extras = useExtras("produto");
  const campoMarca = (extras.data ?? []).find((c) => /marca/i.test(c.nome));
  const campoModelo = (extras.data ?? []).find((c) => c !== campoMarca && /modelo/i.test(c.nome));
  // erro-silencioso: o erro aparece nos campos do reajuste (ErroOpcoes), usados pelas duas vistas
  const lojas = useLojas();
  const verCusto = can(PERM_VER_CUSTO);

  const [f, setF] = useEstadoDaTela("reaj-filtro", { grupo_id: "", fornecedor_id: "", fornecedor_nome: "", marca: "", q: "", ativos: true, compra: "", loja_id: "", situacao: "", modelo: "" });
  const [r, setR] = useEstadoDaTela("reaj-regra", { sentido: "aumentar" as "aumentar" | "reduzir", modo: "percentual" as "percentual" | "valor", valor: "", preco: true, custo: false, tabela_id: "", arredondar: "nenhum" });
  const [descricao, setDescricao] = useEstadoDaTela("reaj-descricao", "");
  const [corpo, setCorpo] = useEstadoDaTela<Corpo | null>("reaj-corpo", null);
  const [pagina, setPagina] = useEstadoDaTela("reaj-pagina", 1);
  const [confirmou, setConfirmou] = useEstadoDaTela("reaj-confirmou", false);
  const [erro, setErro] = useEstadoDaTela("reaj-erro", "");
  const [aplicando, setAplicando] = useEstadoDaTela("reaj-aplicando", false);
  const [resultado, setResultado] = useEstadoDaTela<Resultado | null>("reaj-resultado", null);
  // a resposta perdida seguida de nova confirmação usa a mesma chave: o percentual não é aplicado de novo
  const intencao = useIntencaoDaTela("reajuste");

  const montar = (): Corpo | null => {
    const v = apiNum(r.valor);
    if (!v || Number(v) <= 0) return null;
    const campos: ("preco" | "custo")[] = [];
    if (r.preco) campos.push("preco");
    if (r.custo && verCusto) campos.push("custo");
    if (!campos.length) return null;
    return {
      filtro: {
        grupo_id: f.grupo_id || undefined,
        fornecedor_id: f.fornecedor_id || undefined,
        campo_marca_id: f.marca.trim() && campoMarca ? campoMarca.id : undefined,
        marca: f.marca.trim() || undefined,
        q: f.q.trim() || undefined,
        somente_ativos: f.ativos,
        compra_numero: f.compra ? Number(f.compra) : undefined,
        loja_id: f.loja_id || undefined,
        situacao_estoque: (f.situacao || undefined) as Schemas["FiltroReajuste"]["situacao_estoque"],
        campo_modelo_id: f.modelo.trim() && campoModelo ? campoModelo.id : undefined,
        modelo: f.modelo.trim() || undefined,
      },
      regra: {
        modo: r.modo,
        valor: (r.sentido === "reduzir" ? "-" : "") + v,
        campos,
        arredondar: r.arredondar as "nenhum",
        tabela_id: r.preco && r.tabela_id ? r.tabela_id : undefined,
      },
    };
  };

  const previa = useQuery({
    queryKey: ["reajuste-previa", corpo, pagina],
    enabled: !!corpo,
    queryFn: () => api.call(api.client.POST("/reajustes-preco/previa", { body: { ...corpo!, pagina, por_pagina: POR_PAGINA } })),
    placeholderData: keepPreviousData,
    staleTime: 0,
  });
  const p: Previa | undefined = previa.data;
  const erroCompra = previa.error instanceof ApiError ? previa.error.fields["filtro.compra_numero"] : undefined;

  const verPrevia = () => {
    const c = montar();
    if (!c) {
      setErro(!r.preco && !(r.custo && verCusto) ? "Selecione o que será reajustado: preço de venda e/ou custo." : "Informe o valor do reajuste (maior que zero).");
      return;
    }
    setErro("");
    setResultado(null);
    setConfirmou(false);
    setPagina(1);
    setCorpo(c);
    qc.invalidateQueries({ queryKey: ["reajuste-previa"] });
  };

  const exportar = async (formato: "xlsx" | "csv") => {
    if (!corpo) return;
    await baixar(`/reajustes-preco/previa/exportar?formato=${formato}`, { corpo, sucesso: "Prévia exportada", falha: "Não foi possível exportar." });
  };

  /** `onde`: a tabela e as lojas, ditas na confirmação do celular. */
  const aplicar = async (onde = "", protegido = false) => {
    if (!corpo || !p) return;
    const ok = await confirm(
      "Aplicar o reajuste?",
      `${contagem(p.afetados, "produto muda", "produtos mudam")} de valor${onde}${p.margem_negativa ? `, ${contagem(p.margem_negativa, "fica", "ficam")} com margem negativa` : ""}. Será possível desfazer pelo histórico, desde que os produtos não sejam editados depois.`,
      "Aplicar reajuste",
      false,
      "Cancelar",
      protegido,
    );
    if (!ok) return;
    setAplicando(true);
    try {
      const body = { ...corpo, descricao: descricao || undefined, esperado_afetados: p.afetados, confirmar_grande: p.exige_confirmacao ? confirmou : undefined };
      const res = await intencao(body, (chave) => api.call(api.client.POST("/reajustes-preco", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      setResultado(res);
      setCorpo(null);
      for (const k of ["produtos", "reajustes-preco", "reajuste-previa", "tabelas-preco"]) qc.invalidateQueries({ queryKey: [k] }); // chave-dinamica: [rota, "lista", …] em itens/ItensLista.tsx (rota = produtos)
      toast(contagem(res.aplicados, "produto reajustado", "produtos reajustados"));
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível aplicar o reajuste."), "erro");
      if (ehStatus(e, 409)) qc.invalidateQueries({ queryKey: ["reajuste-previa"] });
    } finally {
      setAplicando(false);
    }
  };


  const podeAplicar = !!p && p.afetados > 0 && !p.excedeu_limite && (!p.exige_confirmacao || confirmou) && !aplicando;

  return { f, setF, r, setR, descricao, setDescricao, corpo, pagina, setPagina, confirmou, setConfirmou, erro, aplicando, resultado, previa, p, erroCompra, montar, verPrevia, exportar, aplicar, podeAplicar, baixando, node, grupos, tabelas, extras, lojas, campoMarca, campoModelo, verCusto };
}

export type Reajuste = ReturnType<typeof useReajuste>;

function Novo({ irHistorico }: { irHistorico: () => void }) {
  const st = useReajuste();
  const { descricao, setDescricao, corpo, pagina, setPagina, confirmou, setConfirmou, erro, aplicando, resultado, previa, p, verPrevia, exportar, aplicar, podeAplicar, baixando, node } = st;
  const colunas: ColunaResponsiva[] = [
    { id: "nome", label: "Produto", prioridade: 1, principal: true },
    { id: "atual", label: "Preço atual", prioridade: 1 },
    { id: "novo", label: "Novo preço", prioridade: 1 },
    { id: "var", label: "Variação", prioridade: 2 },
    ...(p?.pode_ver_custo
      ? ([
          { id: "custo", label: "Custo", prioridade: 2 },
          { id: "margem", label: "Markup", prioridade: 2 },
        ] as ColunaResponsiva[])
      : []),
    { id: "sit", label: "Situação", prioridade: 1 },
  ];

  return (
    <div className="reaj" data-testid="reajuste-novo">
      <section className="fsec">
        <header>
          <h2>1. Quais produtos</h2>
          <p>Deixe tudo vazio para reajustar todos os produtos ativos.</p>
        </header>
        <CamposProdutos st={st} />
      </section>

      <section className="fsec">
        <header>
          <h2>2. Qual reajuste</h2>
          <p>Percentual ou valor somado ao atual. Produtos com variações ou kits não são incluídos (reajuste pela ficha).</p>
        </header>
        <CamposRegra st={st} />
        {erro && <p className="err" role="alert">{erro}</p>}
        <div className="reaj-acoes">
          <button className="btn primary" onClick={verPrevia} data-testid="reajuste-ver-previa">
            <MagnifyingGlass className="ic" />
            Ver prévia
          </button>
        </div>
      </section>

      {resultado && (
        <section className="fsec reaj-resultado" data-testid="reajuste-resultado">
          <header>
            <h2>Reajuste aplicado</h2>
            <p>
              {contagem(resultado.aplicados, "produto reajustado", "produtos reajustados")}.{resultado.pulados.length ? ` ${contagem(resultado.pulados.length, "ficou como estava", "ficaram como estavam")}.` : ""}
            </p>
          </header>
          {resultado.pulados.length > 0 && <Pulados lista={resultado.pulados} />}
          <div className="reaj-acoes">
            <button className="btn" onClick={irHistorico}>
              <ArrowCounterClockwise className="ic" />
              Ver no histórico (desfazer)
            </button>
          </div>
        </section>
      )}

      {corpo && (
        <section className="fsec" data-testid="reajuste-previa">
          <header>
            <h2>3. Prévia</h2>
            {p ? (
              <p>
                <b data-testid="reajuste-afetados">{p.afetados}</b> {plural(p.afetados, "produto muda", "produtos mudam")}
                {p.pulados > 0 ? ` · ${contagem(p.pulados, "permanece sem alteração", "permanecem sem alteração")}` : ""}
                {p.tabela_nome ? ` · tabela ${p.tabela_nome}` : ""}.
              </p>
            ) : previa.isError ? null : (
              <p>Calculando…</p>
            )}
          </header>
          {previa.isFetching && !p && <Spinner />}
          {!previa.isFetching && estadoDaLista(previa, false) === "erro" && <ErroCarregar q={previa} oque="a prévia" />}
          {p && (
            <>
              {p.margem_negativa > 0 && (
                <p className="reaj-aviso" role="status">
                  <WarningCircle className="ic" /> {contagem(p.margem_negativa, "produto ficaria", "produtos ficariam")} vendendo abaixo do custo.
                </p>
              )}
              {p.excedeu_limite && (
                <p className="reaj-aviso erro" role="alert">
                  <WarningCircle className="ic" /> O filtro encontrou mais de {p.limite} produtos. Refine o filtro (grupo, fornecedor, marca) e reajuste por partes.
                </p>
              )}
              {p.pode_ver_custo && p.linhas.length > 0 && (
                <p className="muted">
                  <small>Markup = acréscimo sobre o custo (preço ÷ custo − 1), não a margem sobre a venda.</small>
                </p>
              )}
              {p.linhas.length === 0 ? (
                <Empty title="Nenhum produto neste filtro" text="Altere o grupo, o fornecedor ou a busca." />
              ) : (
                <TabelaResponsiva rotulo="3. Prévia" colunas={colunas} reiniciar={`${pagina}`}>
                  <table className="reaj-tabela">
                    <thead>
                      <tr>
                        <th>Produto</th>
                        <th className="r">Preço atual</th>
                        <th className="r">Novo preço</th>
                        <th className="r">Variação</th>
                        {p.pode_ver_custo && (
                          <>
                            <th className="r">Custo</th>
                            <th className="r" title="Acréscimo sobre o custo: preço ÷ custo − 1">Markup</th>
                          </>
                        )}
                        <th>Situação</th>
                      </tr>
                    </thead>
                    <tbody>
                      {p.linhas.map((l) => (
                        linhaPrevia(l, p.pode_ver_custo)
                      ))}
                    </tbody>
                  </table>
                </TabelaResponsiva>
              )}
              <RodapePaginacao pagina={pagina} total={p.total} tamanho={POR_PAGINA} paginar={setPagina} texto={<>{p.total} produtos no filtro · página {pagina}</>} esconder="tudo" />
              <div className="reaj-fim">
                <Field label="Nome no histórico (opcional)" hint="Ex.: Fornecedor X, +8%">
                  <Input value={descricao} onChange={(e) => setDescricao(e.target.value)} maxLength={200} />
                </Field>
                {p.exige_confirmacao && (
                  <label className="reaj-confirma">
                    <input type="checkbox" checked={confirmou} onChange={(e) => setConfirmou(e.target.checked)} data-testid="reajuste-confirmar-grande" />
                    <span>
                      <b>Reajuste grande.</b> {p.motivo_confirmacao} Confirmo a revisão da prévia.
                    </span>
                  </label>
                )}
                <div className="reaj-acoes">
                  <button className="btn" onClick={() => exportar("xlsx")} disabled={baixando}>
                    <DownloadSimple className="ic" />
                    Excel
                  </button>
                  <button className="btn" onClick={() => exportar("csv")} disabled={baixando}>
                    <DownloadSimple className="ic" />
                    CSV
                  </button>
                  <button className="btn primary" onClick={() => void aplicar()} disabled={!podeAplicar} data-testid="reajuste-aplicar">
                    {aplicando ? <Spinner /> : null}
                    Aplicar reajuste
                  </button>
                </div>
              </div>
            </>
          )}
        </section>
      )}
      {node}
    </div>
  );
}

/** Quais produtos entram no reajuste. */
export function CamposProdutos({ st }: { st: Reajuste }) {
  const can = useCan();
  const { f, setF, grupos, campoMarca, campoModelo, extras, lojas, erroCompra } = st;
  return (
    <div className="fgrid reaj-grid">
      <Field label="Grupo">
        <SelectBusca value={f.grupo_id} onChange={(e) => setF({ ...f, grupo_id: e.target.value })} placeholder="Todos os grupos" options={(grupos.data ?? []).map((g) => ({ value: g.id, label: nomeGrupo(g) }))} />
        <ErroOpcoes q={grupos} oque={OQUE.grupos} />
      </Field>
      <div className="f">
        <span>Fornecedor</span>
        <Popover
          trigger={({ toggle, ref, open }) => (
            <button ref={ref} type="button" className={`chip reaj-chip ${f.fornecedor_id ? "on" : ""}`} onClick={toggle} aria-expanded={open}>
              {f.fornecedor_id ? (
                <>
                  <b>{f.fornecedor_nome}</b>
                </>
              ) : (
                <>
                  <Plus className="ic" />
                  Selecionar fornecedor
                </>
              )}
            </button>
          )}
        >
          {(close) => <FornecedorBusca valor={f.fornecedor_id} aoFechar={close} aoEscolher={(x) => setF({ ...f, fornecedor_id: x.id, fornecedor_nome: x.nome })} aoLimpar={() => setF({ ...f, fornecedor_id: "", fornecedor_nome: "" })} />}
        </Popover>
      </div>
      {campoMarca && (
        <Field label={campoMarca.nome}>
          <Input value={f.marca} onChange={(e) => setF({ ...f, marca: e.target.value })} placeholder={`Parte do nome da ${campoMarca.nome.toLowerCase()}`} />
        </Field>
      )}
      {campoModelo && (
        <Field label={campoModelo.nome}>
          <Input value={f.modelo} onChange={(e) => setF({ ...f, modelo: e.target.value })} placeholder={`Parte do nome do ${campoModelo.nome.toLowerCase()}`} />
        </Field>
      )}
      {/* a marca é um campo extra: sem eles o filtro some (TD-ERRO-LISTAS-d) */}
      <ErroOpcoes q={extras} oque={OQUE.extras} />
      <Field label="Buscar por nome ou código">
        <Input value={f.q} onChange={(e) => setF({ ...f, q: e.target.value })} placeholder="Opcional" />
      </Field>
      <Field label="Situação do estoque">
        <Select
          value={f.situacao}
          onChange={(e) => setF({ ...f, situacao: e.target.value })}
          placeholder="Qualquer"
          options={[
            { value: "sem_estoque", label: "Sem estoque" },
            { value: "com_estoque", label: "Com estoque" },
            { value: "minimo_alcancado", label: "Estoque mínimo alcançado" },
            { value: "maximo_alcancado", label: "Estoque máximo alcançado" },
          ]}
        />
      </Field>
      <ErroOpcoes q={lojas} oque={OQUE.lojas} />
      {(lojas.data ?? []).length > 1 && (
        <Field label="Loja" hint="Para o estoque e o número da compra; vazio = a loja atual">
          <Select value={f.loja_id} onChange={(e) => setF({ ...f, loja_id: e.target.value })} placeholder="Loja atual" options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} />
        </Field>
      )}
      {can("estoque.compras.ver") && (
        <Field label="Número da compra" hint="Apenas os produtos desta compra" error={erroCompra}>
          <Input kind="inteiro" inputMode="numeric" value={f.compra} onChange={(e) => setF({ ...f, compra: digits(e.target.value) })} placeholder="Ex.: 128" data-testid="reajuste-compra" />
        </Field>
      )}
      <label className="f reaj-sw">
        <Switch checked={f.ativos} onChange={(v) => setF({ ...f, ativos: v })} label="Só produtos ativos" />
        <span>Só produtos ativos</span>
      </label>
    </div>
  );
}

/** Qual reajuste fazer. */
export function CamposRegra({ st }: { st: Reajuste }) {
  const { r, setR, verCusto, tabelas } = st;
  return (
    <div className="fgrid reaj-grid">
      <Field label="Tipo de reajuste">
        <Select value={r.sentido} onChange={(e) => setR({ ...r, sentido: e.target.value as never })} options={[{ value: "aumentar", label: "Aumentar" }, { value: "reduzir", label: "Reduzir" }]} />
      </Field>
      <Field label="Em">
        <Select value={r.modo} onChange={(e) => setR({ ...r, modo: e.target.value as never })} options={[{ value: "percentual", label: "Percentual (%)" }, { value: "valor", label: "Valor em reais (R$)" }]} />
      </Field>
      <Field label={r.modo === "percentual" ? "Percentual" : "Valor (R$)"} req>
        <Input kind="decimal" value={r.valor} onChange={(e) => setR({ ...r, valor: e.target.value })} placeholder={r.modo === "percentual" ? "Ex.: 8" : "Ex.: 2,50"} data-testid="reajuste-valor" />
      </Field>
      <Field label="Arredondar o preço de venda">
        <Select
          value={r.arredondar}
          onChange={(e) => setR({ ...r, arredondar: e.target.value })}
          options={[
            { value: "nenhum", label: "Sem arredondar" },
            { value: "00", label: "Terminar em ,00" },
            { value: "50", label: "Terminar em ,50" },
            { value: "90", label: "Terminar em ,90" },
            { value: "99", label: "Terminar em ,99" },
          ]}
        />
      </Field>
      <div className="f s2 reaj-campos">
        <span>Reajustar</span>
        <div>
          <label>
            <input type="checkbox" checked={r.preco} onChange={(e) => setR({ ...r, preco: e.target.checked })} /> Preço de venda
          </label>
          {verCusto && (
            <label>
              <input type="checkbox" checked={r.custo} onChange={(e) => setR({ ...r, custo: e.target.checked })} /> Custo
            </label>
          )}
        </div>
      </div>
      {r.preco && (
        <Field label="Tabela de preço">
          <Select value={r.tabela_id} onChange={(e) => setR({ ...r, tabela_id: e.target.value })} placeholder="Tabela padrão" options={(tabelas.data ?? []).filter((t) => !t.padrao).map((t) => ({ value: t.id, label: t.nome }))} />
          <ErroOpcoes q={tabelas} oque={OQUE.tabelas} />
        </Field>
      )}
    </div>
  );
}

// Função que devolve o <tr> (não componente): o TabelaResponsiva lê as células de cada linha para montar os cartões no celular.
export const situacaoDaLinha = (l: Linha) => (l.pulado ? <span className="muted">{l.motivo}</span> : l.avisos.length ? <span className="reaj-neg">{l.avisos.join(" ")}</span> : <span className="muted">Será alterado</span>);

function linhaPrevia(l: Linha, custo: boolean) {
  const situacao = situacaoDaLinha(l);
  return (
    <tr key={l.item_id} className={l.pulado ? "reaj-pulado" : ""} data-testid="reajuste-linha">
      <td>
        <CelulaProduto foto={l.foto_id}>
          {l.nome}
          <small className="muted mono"> {l.codigo}</small>
        </CelulaProduto>
      </td>
      <td className="r num">{num(l.preco_atual)}</td>
      <td className="r num">
        <b>{num(l.preco_novo)}</b>
      </td>
      <td className="r num">{pct(l.preco_variacao_pct)}</td>
      {custo && (
        <>
          <td className="r num">{l.custo_novo ? `${num(l.custo_atual)} → ${num(l.custo_novo)}` : num(l.custo_atual)}</td>
          <td className="r num">{l.margem_atual_pct ? `${num(l.margem_atual_pct)}% → ${num(l.margem_nova_pct)}%` : "—"}</td>
        </>
      )}
      <td>{situacao}</td>
    </tr>
  );
}

export function Pulados({ lista }: { lista: Schemas["PuladoReajuste"][] }) {
  return (
    <ul className="reaj-pulados" data-testid="reajuste-pulados">
      {lista.slice(0, 50).map((x) => (
        <li key={x.item_id}>
          <b>{x.nome}</b> <small className="muted">{x.motivo}</small>
        </li>
      ))}
      {lista.length > 50 && <li className="muted">e mais {lista.length - 50}…</li>}
    </ul>
  );
}

// ---------- Histórico ----------

const COLUNAS_HIST: ColunaResponsiva[] = [
  { id: "quando", label: "Data", prioridade: 1, principal: true },
  { id: "nome", label: "Reajuste", prioridade: 1 },
  { id: "regra", label: "Regra", prioridade: 2 },
  { id: "por", label: "Por", prioridade: 3 },
  { id: "qtd", label: "Produtos", prioridade: 1 },
  { id: "sit", label: "Situação", prioridade: 1 },
  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
];

function Historico() {
  const [page, setPage] = useEstadoDaTela("reaj-hist-pagina", 1);
  const [aberto, setAberto] = useEstadoDaTela<string | null>("reaj-hist-aberto", null);
  const lista = useQuery({
    queryKey: ["reajustes-preco", page],
    queryFn: () => api.call(api.client.GET("/reajustes-preco", { params: { query: { page, per_page: 25 } } })),
    placeholderData: keepPreviousData,
  });
  if (lista.isLoading) return <Spinner />;
  if (estadoDaLista(lista, false) === "erro") return <ErroCarregar q={lista} oque="os reajustes" />;
  if (!lista.data?.items.length) return <Empty title="Nenhum reajuste ainda" text="Os reajustes aplicados aparecem aqui, com o botão de desfazer." />;
  return (
    <div data-testid="reajuste-historico">
      <AvisoAtualizar q={lista} />
      <TabelaResponsiva rotulo="Histórico" colunas={COLUNAS_HIST} semEnvoltorioDesktop>
        <table>
          <thead>
            <tr>
              <th>Data</th>
              <th>Reajuste</th>
              <th>Regra</th>
              <th>Por</th>
              <th className="r">Produtos</th>
              <th>Situação</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {lista.data.items.map((x) => (
              <tr key={x.id} data-testid="reajuste-hist-linha">
                <td>{dataHoraBR(x.aplicado_em)}</td>
                <td>{x.descricao || "Sem nome"}</td>
                <td className="muted">{RESUMO_REGRA(x.regra)}</td>
                <td className="muted">{x.aplicado_por}</td>
                <td className="r num">{x.aplicados}</td>
                <td>{x.desfeito_em ? <span className="muted">Desfeito em {dataHoraBR(x.desfeito_em)}</span> : "Aplicado"}</td>
                <td className="r">
                  <button className="btn" onClick={() => setAberto(x.id)} data-testid="reajuste-ver">
                    Ver
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </TabelaResponsiva>
      <RodapePaginacao pagina={page} total={lista.data.total} tamanho={25} paginar={setPage} nome="reajustes" esconder="tudo" />
      {aberto && <Detalhe id={aberto} onClose={() => setAberto(null)} />}
    </div>
  );
}

function Detalhe({ id, onClose }: { id: string; onClose: () => void }) {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const [feito, setFeito] = useState<Schemas["ResultadoDesfazer"] | null>(null);
  const d = useQuery({ queryKey: ["reajustes-preco", "detalhe", id], queryFn: () => api.call(api.client.GET("/reajustes-preco/{id}", { params: { path: { id } } })) });
  // a trava fica na tela (o detalhe é remontado ao girar o aparelho); a confirmação fica fora dela
  const { executar: enviarDesfazer, ocupado: desfazendo } = useAcaoUnicaDaTela(`reaj-desfazer:${id}`, async () => {
    try {
      const r = await api.call(api.client.POST("/reajustes-preco/{id}/desfazer", { params: { path: { id } } }));
      setFeito(r);
      for (const k of ["produtos", "reajustes-preco"]) qc.invalidateQueries({ queryKey: [k] }); // chave-dinamica: [rota, "lista", …] em itens/ItensLista.tsx (rota = produtos)
      toast(contagem(r.restaurados, "produto restaurado", "produtos restaurados"));
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível desfazer."), "erro");
    }
  });
  const desfazer = async () => {
    const ok = await confirm("Desfazer o reajuste?", "Os preços e custos retornam aos valores anteriores apenas nos produtos não editados após o reajuste. Os demais permanecem sem alteração. Só é possível desfazer uma vez.", "Desfazer reajuste", true);
    if (ok) await enviarDesfazer();
  };
  const x = d.data;
  const resumoDesfeito = feito ?? x?.desfeito_resumo;
  return (
    <Modal
      open
      onClose={onClose}
      wide
      title={x?.descricao || "Reajuste de preços"}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Fechar
          </button>
          {x?.pode_desfazer && !feito && (
            <button className="btn danger" onClick={desfazer} disabled={desfazendo} data-testid="reajuste-desfazer">
              <ArrowCounterClockwise className="ic" />
              Desfazer o reajuste
            </button>
          )}
        </>
      }
    >
      {!x && estadoDaLista(d, false) === "erro" ? (
        <ErroCarregar q={d} oque="o reajuste" />
      ) : !x ? (
        <Spinner />
      ) : (
        <div className="reaj-detalhe">
          <p className="muted">
            {RESUMO_REGRA(x.regra)} · {x.tabela_nome ? `tabela ${x.tabela_nome} · ` : ""}aplicado por {x.aplicado_por} em {dataHoraBR(x.aplicado_em)}
          </p>
          {resumoDesfeito && (
            <p className="reaj-aviso" data-testid="reajuste-desfeito">
              Desfeito: {contagem(resumoDesfeito.restaurados, "produto voltou", "produtos voltaram")} ao valor de antes
              {resumoDesfeito.pulados.length ? `; ${contagem(resumoDesfeito.pulados.length, "ficou como estava", "ficaram como estavam")}` : ""}.
            </p>
          )}
          {resumoDesfeito && resumoDesfeito.pulados.length > 0 && <Pulados lista={resumoDesfeito.pulados} />}
          <TabelaResponsiva
            rotulo="Itens do reajuste"
            semEnvoltorioDesktop
            colunas={[
              { id: "nome", label: "Produto", prioridade: 1, principal: true },
              { id: "campo", label: "Campo", prioridade: 1 },
              { id: "antes", label: "Valor atual", prioridade: 1 },
              { id: "depois", label: "Novo valor", prioridade: 1 },
            ]}
          >
            <table>
              <thead>
                <tr>
                  <th>Produto</th>
                  <th>Campo</th>
                  <th className="r">Valor atual</th>
                  <th className="r">Novo valor</th>
                </tr>
              </thead>
              <tbody>
                {x.itens.map((i) => (
                  <tr key={`${i.item_id}-${i.campo}`}>
                    <td>
                      {i.nome}
                      <small className="muted mono"> {i.codigo}</small>
                    </td>
                    <td>{i.campo === "preco" ? "Preço de venda" : "Custo"}</td>
                    <td className="r num">{num(i.valor_antes)}</td>
                    <td className="r num">{num(i.valor_depois)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
          {x.pulados_lista.length > 0 && (
            <>
              <h3 className="reaj-h3">Mantidos sem alteração ({x.pulados})</h3>
              <Pulados lista={x.pulados_lista} />
            </>
          )}
        </div>
      )}
      {node}
    </Modal>
  );
}
