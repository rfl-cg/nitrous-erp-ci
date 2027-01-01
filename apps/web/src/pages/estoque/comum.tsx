import { buscarItens, conferirItens, obterItem } from "../../lib/listas-apoio";
import { useConfigGerais } from "../../lib/gerais";
import type { Schemas } from "@nitrous/api-client";
import { CalendarBlank, CheckCircle, Trash } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { brl, docAlfa } from "../../lib/format";
import { nenhum } from "../../lib/plural";
import { fmtMesAno, fmtDiaISO, hojeISO, intervaloDaSemana, mesDe, periodoDoMes, ultimosDias, type Periodo } from "../../lib/datas.ts";
import { api, useCan } from "../../lib/session";
import { Popover, Tabs, ThAcoes } from "../../ui/ui";
import { EntradaNumeroExtra } from "../cadastros/FiltroCampoExtra";
import { ErroApoio, ErroOpcoes } from "../../ui/ErroCarregar";
import { BuscaSelect } from "../itens/comum";
import { OQUE } from "../../lib/nomes-apoio";
import { CamposLote, EscolherLote, loteVazio, resumoLotes, type LoteCampos, type LoteEscolha } from "./loteComum";
import { apiNum, parseNum, qtd } from "../../lib/numeros";
import "./estoque.css";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { Destaque } from "../../ui/Sugestao";


type Aba = { value: string; label: string; perm: string };

/** As abas de um módulo (as mesmas opções do submenu do dock), só as que a pessoa pode abrir. */
function AbasModulo({ abas }: { abas: Aba[] }) {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const nav = useNavigate();
  const can = useCan();
  const items = abas.filter((i) => can(i.perm));
  const atual = items.find((i) => path.startsWith(i.value))?.value ?? items[0]?.value;
  return <Tabs className="reveal" items={items} value={atual} onChange={(v) => nav({ to: v })} />;
}

export function EstoqueTabs() {
  return (
    <AbasModulo
      abas={[
        { value: "/estoque/movimentacoes", label: "Movimentações", perm: "estoque.movimentacoes.ver" },
        { value: "/estoque/lotes", label: "Lotes e validade", perm: "estoque.movimentacoes.ver|relatorios.estoque.ver" },
        { value: "/estoque/custos", label: "Custo por loja", perm: "relatorios.custos.ver" },
        { value: "/estoque/ajustes", label: "Ajustes", perm: "estoque.ajustes.ver" },
        { value: "/estoque/contagens", label: "Contagens", perm: "estoque.contagens.ver" },
        { value: "/estoque/transferencias", label: "Transferências", perm: "estoque.transferencias.ver" },
        { value: "/estoque/lista-espera", label: "Lista de espera", perm: "estoque.movimentacoes.ver|vendas.orcamentos.ver|vendas.vendas.ver" },
      ]}
    />
  );
}

/** MENU-62: Compras é um módulo à parte; reúne também as notas dos fornecedores, que as rotas guardam em /fiscal. */
export function ComprasTabs() {
  return (
    <AbasModulo
      abas={[
        { value: "/estoque/cotacoes", label: "Cotações", perm: "estoque.cotacoes.ver" },
        { value: "/estoque/compras-produtos", label: "Compras de produtos", perm: "estoque.compras.ver" },
        { value: "/estoque/compras-servicos", label: "Compras de serviços", perm: "estoque.compras.ver" },
        { value: "/fiscal/notas-compras", label: "Notas de compras", perm: "fiscal.compras.ver" },
        { value: "/fiscal/importar-xml", label: "Importar XML", perm: "fiscal.notas.criar" },
        { value: "/estoque/auxiliares", label: "Configurações de compras", perm: "estoque.auxiliares.ver" },
      ]}
    />
  );
}

export const useSituacoes = () => useQuery({ queryKey: ["situacoes-compra"], queryFn: () => api.call(api.client.GET("/situacoes-compra")), staleTime: 60_000 });

export const CORES: { v: string; c: string }[] = [
  { v: "cinza", c: "#94928b" },
  { v: "azul", c: "#2f5f98" },
  { v: "verde", c: "#1f7a4a" },
  { v: "amarelo", c: "#9a6200" },
  { v: "laranja", c: "#e0531f" },
  { v: "vermelho", c: "#b42318" },
  { v: "roxo", c: "#7a3fb0" },
];

export function SituacaoSelo({ s }: { s: { nome: string; cor: string } }) {
  return <span className={`status sit-${s.cor}`}>{s.nome}</span>;
}

/** "2026-11-05" → "05/11/2026" sem passar por fuso horário. */
export const dataBRd = (iso?: string | null) => fmtDiaISO(iso, "—");
/** Hoje pelo fuso do navegador (não o de Brasília). */
export const hoje = () => hojeISO(null);
export const nomeMes = (d: Date) => fmtMesAno(d);

// ---------- Seletor de período (padrão: mês atual) ----------
// `Periodo` e `periodoDoMes` moram em lib/datas.ts (ROB-152: o teste node não carrega .tsx); as telas seguem importando daqui.
export { periodoDoMes, type Periodo } from "../../lib/datas.ts";

/** Os atalhos de período do seletor; a folha de filtros do celular usa os mesmos (CEL-06). */
export function atalhosDePeriodo(proximo: boolean): { l: string; p: () => Periodo }[] {
  const h = hojeISO(); // o dia de Brasília, o mesmo dos Relatórios e do Painel (DUP-228)
  const ops = [
    { l: "Hoje", p: () => ({ de: h, ate: h, rotulo: "Hoje" }) },
    // Aqui a semana vai de domingo a sábado e «Últimos 30 dias» começa 30 dias antes de hoje (regra de hoje; veja PENDENCIAS.md).
    { l: "Esta semana", p: () => ({ ...intervaloDaSemana(0, h), rotulo: "Esta semana" }) },
    { l: "Mês passado", p: () => periodoDoMes(-1, h) },
    { l: "Este mês", p: () => periodoDoMes(0, h) },
    ...(proximo ? [{ l: "Próximo mês", p: () => periodoDoMes(1, h) }] : []),
    { l: "Últimos 30 dias", p: () => ({ ...ultimosDias(30, h, false), rotulo: "Últimos 30 dias" }) },
    { l: "Todo o período", p: () => ({ de: "", ate: "", rotulo: "Todo o período" }) },
  ];
  return ops;
}

export function PeriodoPicker({ valor, onChange, proximo = false }: { valor: Periodo; onChange: (p: Periodo) => void; proximo?: boolean }) {
  const [de, setDe] = useState(valor.de);
  const [ate, setAte] = useState(valor.ate);
  return (
    <Popover
      align="right"
      trigger={({ toggle, ref, open }) => (
        <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} data-testid="periodo">
          <CalendarBlank className="ic" />
          {valor.rotulo}
        </button>
      )}
    >
      {(close) => (
        <div className="periodo-pop">
          <div className="h">Período</div>
          {atalhosDePeriodo(proximo).map((o) => (
            <button key={o.l} className="it" onClick={() => (onChange(o.p()), close())}>
              {o.l}
              {valor.rotulo === o.p().rotulo && <CheckCircle className="ic chk" />}
            </button>
          ))}
          <div className="sep" />
          <div className="h">Selecione o período</div>
          <div className="row2">
            <input type="date" value={de} onChange={(e) => setDe(e.target.value)} aria-label="De" />
            <input type="date" value={ate} onChange={(e) => setAte(e.target.value)} aria-label="Até" />
          </div>
          <button className="btn" style={{ width: "100%", marginTop: 6, justifyContent: "center" }} disabled={!de || !ate} onClick={() => (onChange({ de, ate, rotulo: `${dataBRd(de)} a ${dataBRd(ate)}` }), close())}>
            Aplicar
          </button>
        </div>
      )}
    </Popover>
  );
}

/** Estado vazio do período, com atalho para o mês do último registro. */
export function VazioPeriodo({ periodo, ultimoEm, oque, artigo, onVer, acao, icon }: { periodo: Periodo; ultimoEm?: string | null; oque: string; artigo: "o" | "a"; onVer: (p: Periodo) => void; acao?: ReactNode; icon: ReactNode }) {
  const ult = ultimoEm ? new Date(ultimoEm) : null;
  const filtrado = periodo.rotulo !== "Todo o período";
  return (
    <div className="empty-card reveal">
      <div className="ico">{icon}</div>
      <h3>
        {nenhum(artigo, oque)} {filtrado ? (periodo.rotulo.startsWith("Hoje") ? "hoje" : `em ${periodo.rotulo.toLowerCase()}`) : "ainda"}
      </h3>
      {ult && filtrado && <p>O último registro é de {nomeMes(ult)}.</p>}
      <div className="btns">
        {ult && filtrado && (
          <button className="btn" onClick={() => onVer(mesDe(ult))}>
            Ver {nomeMes(ult)}
          </button>
        )}
        {acao}
      </div>
    </div>
  );
}

// ---------- Busca de produtos/serviços ----------
export type Sugestao = Schemas["Sugestao"];

/** `uso`: onde a busca vale. O código de uma embalagem só de compra não vira embalagem numa venda (e vice-versa): acha o produto, sem a embalagem. */
export function BuscaItem({ onPick, tipo, placeholder = "Buscar produto por nome, código ou leitor", uso, abrirCom }: { onPick: (s: Sugestao) => void; tipo?: "produto" | "servico"; placeholder?: string; uso?: "compra" | "venda"; abrirCom?: { texto: string } | null }) {
  return (
    <BuscaSelect<Sugestao>
      abrirCom={abrirCom}
      label={placeholder}
      placeholder={placeholder}
      buscar={(q, sinal) => buscarItens(q, tipo, uso, sinal)}
      recentes={{
        // cada uso tem a sua lista: o que não se vende pode continuar entre os escolhidos da compra
        tipo: `item-${tipo ?? "todos"}-${uso ?? "geral"}`,
        titulo: tipo === "servico" ? "Serviços selecionados recentemente" : "Produtos selecionados recentemente",
        // a caixa lida pelo leitor não é lembrada: o toque no escolhido incluiria a unidade no lugar dela
        de: (s) => (s.embalagem_id ? null : { id: s.id, nome: s.nome, foto: s.foto_id ?? null, servico: s.tipo === "servico" }),
        conferir: conferirItens(tipo),
        obter: obterItem(tipo),
      }}
      render={(s, q) => (
        <CelulaProduto foto={s.foto_id}>
          <Destaque texto={s.nome} q={q} />
          <small>
            <Destaque texto={s.codigo} q={q} />
            {s.tipo === "produto" && ` · estoque ${qtd(s.estoque)} ${s.unidade_sigla}`}
            {s.tipo === "servico" && " · serviço"}
            {s.embalagem_id && ` · ${s.embalagem_sigla} (${qtd(s.embalagem_fator)} ${s.unidade_sigla})`}
          </small>
        </CelulaProduto>
      )}
      onPick={onPick}
      exato={(s, q) => !!s.embalagem_id || s.codigo_barras === q || s.codigo === q}
    />
  );
}

/** Linhas simples de quantidade (ajuste e transferência). */
export type LinhaQtd = {
  item_id: string;
  nome: string;
  /** foto principal, só para a linha mostrar */
  foto_id?: string | null;
  codigo: string;
  unidade: string;
  saldo: string;
  quantidade: string;
  custo: string;
  /** OE-26: o produto controla lote e validade */
  controla_lote?: boolean;
  validade_obrigatoria?: boolean;
  /** entrada: lote digitado */
  lote?: LoteCampos;
  /** saída: lotes escolhidos (vazio = o sistema escolhe, FEFO ou FIFO do produto) */
  lotes_saida?: LoteEscolha[];
};

export function TabelaQtd({
  nome,
  linhas,
  onChange,
  saldoLabel = "Saldo atual",
  depois,
  erros = {},
  extra,
  lotes,
  lojaId,
}: {
  /** A11Y-27: o nome da tabela para o leitor de tela («Itens do ajuste», «Itens da transferência») */
  nome: string;
  /** loja de origem dos lotes (transferência) */
  lojaId?: string;
  /** OE-26: entrada pede lote e validade nos produtos que controlam lote; saída deixa escolher o lote */
  lotes?: "entrada" | "saida";
  linhas: LinhaQtd[];
  onChange: (l: LinhaQtd[]) => void;
  saldoLabel?: string;
  depois?: (l: LinhaQtd) => number;
  erros?: Record<string, string>;
  extra?: { th: string; td: (l: LinhaQtd) => ReactNode };
}) {
  const gerais = useConfigGerais();
  const inteiros = gerais.data?.casas_quantidades === 0;
  // mudar a quantidade desfaz os lotes escolhidos (valiam para a quantidade antiga): a saída volta a ser automática
  const set = (i: number, k: keyof LinhaQtd, v: string) =>
    onChange(linhas.map((l, j) => (j === i ? { ...l, [k]: v, ...(k === "quantidade" && l.lotes_saida?.length ? { lotes_saida: undefined } : {}) } : l)));
  const [escolhendo, setEscolhendo] = useState<number | null>(null);
  const patch = (i: number, p: Partial<LinhaQtd>) => onChange(linhas.map((l, j) => (j === i ? { ...l, ...p } : l)));
  const alvo = escolhendo !== null ? linhas[escolhendo] : undefined;
  return (
    <>
      <ErroApoio consultas={[[gerais, OQUE.casas]]} />
      <div className="table-wrap">
        <table aria-label={nome} className="itab linhas-cartoes">
          <thead>
            <tr>
              <th>Produto</th>
              <th className="r">{saldoLabel}</th>
              {extra && <th className="r">{extra.th}</th>}
              <th className="r">Quantidade</th>
              <th className="r">Custo unit.</th>
              <th className="r">Subtotal</th>
              {depois && <th className="r">Saldo depois</th>}
              <ThAcoes rotulo="Remover" />
            </tr>
          </thead>
          <tbody>
            {linhas.length === 0 && (
              <tr>
                <td colSpan={8} className="empty" style={{ padding: 18 }} data-label="Produto">
                  Busque um produto abaixo para adicionar
                </td>
              </tr>
            )}
            {linhas.map((l, i) => {
              const sub = (parseNum(l.quantidade) || 0) * (parseNum(l.custo) || 0);
              const e = erros[`itens.${i}.quantidade`];
              return (
                <tr key={l.item_id}>
                  <td className="nome" data-label="Produto">
                    <CelulaProduto foto={l.foto_id}>
                      <b>{l.nome}</b>
                      <small>{l.codigo}</small>
                    </CelulaProduto>
                    {lotes === "entrada" && l.controla_lote && (
                      <div className="lote-cel">
                        <CamposLote
                          nome={l.nome}
                          valor={l.lote ?? loteVazio()}
                          onChange={(v) => patch(i, { lote: v })}
                          obrigatorioValidade={l.validade_obrigatoria !== false}
                          erros={{ lote: erros[`itens.${i}.lote`], validade: erros[`itens.${i}.validade`], fabricacao: erros[`itens.${i}.fabricacao`] }}
                        />
                      </div>
                    )}
                    {lotes === "saida" && l.controla_lote && (
                      <div className="lote-cel">
                        <button type="button" className="lote-chip" onClick={() => setEscolhendo(i)} data-testid="escolher-lote">
                          {l.lotes_saida?.length ? `Lote: ${resumoLotes(l.lotes_saida)}` : "Lote: automático (vence primeiro) · Selecionar lote"}
                        </button>
                      </div>
                    )}
                  </td>
                  <td className="r num muted" data-label={saldoLabel}>
                    {qtd(l.saldo)} {l.unidade}
                  </td>
                  {extra && <td className="r num muted" data-label={extra.th}>{extra.td(l)}</td>}
                  <td className="r" data-label="Quantidade">
                    <input className={`cell num ${e ? "invalid" : ""}`} inputMode={inteiros ? "numeric" : "decimal"} value={l.quantidade} onChange={(ev) => set(i, "quantidade", ev.target.value)} aria-label={`Quantidade de ${l.nome}`} autoFocus={i === linhas.length - 1 && !l.quantidade} />
                    {e && <small className="err">{e}</small>}
                  </td>
                  <td className="r num" data-label="Custo unit.">{l.custo === "" ? "—" : brl(parseNum(l.custo) || 0)}</td>
                  <td className="r num" data-label="Subtotal">{l.custo === "" ? "—" : brl(sub)}</td>
                  {depois && (
                    <td className="r num" data-label="Saldo depois">
                      <b className={depois(l) < 0 ? "estq neg" : ""}>{qtd(depois(l))}</b>
                    </td>
                  )}
                  <td>
                    <button className="icon-btn rm" onClick={() => onChange(linhas.filter((_, j) => j !== i))} aria-label={`Remover ${l.nome}`}>
                      <Trash className="ic" />
                    </button>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
        {alvo && escolhendo !== null && (
          <EscolherLote open onClose={() => setEscolhendo(null)} itemId={alvo.item_id} nome={alvo.nome} quantidade={alvo.quantidade} uso="saida" lojaId={lojaId} inicial={alvo.lotes_saida} onUsar={(ls) => patch(escolhendo, { lotes_saida: ls })} />
        )}
      </div>
    </>
  );
}

/** Linhas do corpo do ajuste ou da transferência (OE-26): o produto com lotes escolhidos vira uma linha por lote; na entrada vão lote, validade e fabricação. */
export type ItemCorpoQtd = { item_id: string; quantidade: string; lote_id?: string; lote?: string; validade?: string; fabricacao?: string };
export function corpoLinhasQtd(linhas: LinhaQtd[], tipo: "entrada" | "saida"): ItemCorpoQtd[] {
  return linhas.flatMap((l): ItemCorpoQtd[] => {
    // lotes que já não somam a quantidade da linha não valem: a saída volta a ser automática (FEFO ou FIFO do produto)
    const somaLotes = (l.lotes_saida ?? []).reduce((a, x) => a + (parseNum(x.quantidade) || 0), 0);
    if (tipo === "saida" && l.controla_lote && l.lotes_saida?.length && Math.abs(somaLotes - (parseNum(l.quantidade) || 0)) < 0.0005) return l.lotes_saida.map((x) => ({ item_id: l.item_id, quantidade: apiNum(x.quantidade), lote_id: x.lote_id }));
    const lote = tipo === "entrada" && l.controla_lote ? l.lote : undefined;
    return [{ item_id: l.item_id, quantidade: apiNum(l.quantidade), ...(lote ? { lote: lote.lote, validade: lote.validade || undefined, fabricacao: lote.fabricacao || undefined } : {}) }];
  });
}

/** Custo final do produto para preencher a linha. */
export async function custoDoItem(id: string, operacao: "compra" | "ajuste" | "transferencia", tipo: "produto" | "servico" = "produto") {
  return api.call(api.client.GET(tipo === "produto" ? "/produtos/{id}/para-operacao-estoque" : "/servicos/{id}/para-operacao-estoque", {
    params: { path: { id }, query: { operacao } },
  }));
}

/** Campos extras de compras, cotações, vendas, lançamentos, CRM e funcionários (todos os tipos: texto, número, data, lista, múltipla, CPF, CNPJ). */
export function CamposExtrasInputs({ entidade, valores, onChange, erros = {}, somente }: { somente?: string[]; entidade: "compra" | "cotacao" | "orcamento" | "venda" | "lancamento" | "oportunidade" | "prospeccao" | "funcionario"; valores: Record<string, unknown>; onChange: (v: Record<string, unknown>) => void; erros?: Record<string, string> }) {
  const extras = useQuery({ queryKey: ["campos-extras", entidade], queryFn: () => api.call(api.client.GET("/campos-extras", { params: { query: { entidade } } })), staleTime: 60_000 });
  // sem os campos extras a compra seria salva sem eles (e os obrigatórios só reclamariam no servidor): avisa com «Tentar de novo» (TD-ERRO-LISTAS-b)
  if (!extras.data?.length) return <ErroOpcoes q={extras} oque="os campos extras" />;
  const campos = extras.data.filter((c) => !somente || somente.includes(c.id));
  if (!campos.length) return null;
  return (
    <div className="fgrid g4 cx-extras" style={{ marginTop: 14 }}>
      {campos.map((c) => {
        const v = valores[c.id];
        const on = (val: unknown) => onChange({ ...valores, [c.id]: val });
        const e = erros[`campos_extras.${c.id}`];
        return (
          <div key={c.id} className={`f ${e ? "has-error" : ""}`}>
            <span>
              {c.nome}
              {c.obrigatorio && " *"}
            </span>
            {c.tipo === "sim_nao" ? (
              <select value={v === true ? "sim" : v === false ? "nao" : ""} onChange={(ev) => on(ev.target.value === "" ? "" : ev.target.value === "sim")} aria-label={c.nome}>
                <option value="">Selecione</option>
                <option value="sim">Sim</option>
                <option value="nao">Não</option>
              </select>
            ) : c.tipo === "lista" ? (
              <select value={String(v ?? "")} onChange={(ev) => on(ev.target.value)} aria-label={c.nome}>
                <option value="">Selecione</option>
                {c.opcoes.map((o) => (
                  <option key={o}>{o}</option>
                ))}
              </select>
            ) : c.tipo === "multipla" ? (
              <div className="toggles" style={{ margin: 0, padding: 0, border: 0 }}>
                {c.opcoes.map((o) => {
                  const sel = Array.isArray(v) ? (v as string[]) : [];
                  return (
                    <label key={o}>
                      <input type="checkbox" checked={sel.includes(o)} onChange={(ev) => on(ev.target.checked ? [...sel, o] : sel.filter((x) => x !== o))} />
                      {o}
                    </label>
                  );
                })}
              </div>
            ) : c.tipo === "numero" ? (
              <EntradaNumeroExtra valor={v} onChange={on} aria-label={c.nome} />
            ) : (
              <input type={c.tipo === "data" ? "date" : "text"} inputMode={c.tipo === "cpf" ? "numeric" : undefined} value={String(v ?? "")} onChange={(ev) => on(c.tipo === "cnpj" ? docAlfa(ev.target.value) : ev.target.value)} aria-label={c.nome} />
            )}
            {e && <small className="err">{e}</small>}
          </div>
        );
      })}
    </div>
  );
}
