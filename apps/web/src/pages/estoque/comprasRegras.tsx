// Regras, tipos, filtros e hooks compartilhados de Compras (computador, tablet e celular — CEL-10).
// A vista do celular consome os mesmos hooks e consultas da tela do computador, sem duplicar lógica.
import { ApiError, ehProblema, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { somaDias } from "../../lib/datas";
import { msgCampos, msgErroLocal, msgErroSimples, msgFixa, temErrosDeCampo } from "../../lib/erro";
import { brl, contagem, plural } from "../../lib/format";
import { useConfigGerais } from "../../lib/gerais";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { useCentros, useCustoOculto } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { apiNum, arred, n2, numeroEntre, parseNum, qtd } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { useLinhasComId } from "../../lib/useLinhasComId";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { acaoConflitoDeEdicao, acaoDoConflito } from "../../lib/versao-edicao";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { simularCondicao, useCondicoes } from "../financeiro/condicoes";
import { quantidadeEditavel, unitario } from "../itens/comum";
import { contaEmbalagem, embalagensDe, reverEmbalagens, SeletorEmbalagem, useEmbalagens, type Embalagem } from "../itens/embalagens";
import { arquivoXMLLido, consumirPreviaCompraXML, guardarPreviaCompraXML, MSG_SEM_PREVIA } from "./compraXML";
import { custoDoItem, dataBRd, hoje, useSituacoes } from "./comum";
import type { LoteCampos } from "./loteComum";

export type RotaCompra = "compras-produtos" | "compras-servicos";

export const TIPOC: Record<RotaCompra, { tipo: "produto" | "servico"; titulo: string; nome: string }> = {
  "compras-produtos": { tipo: "produto", titulo: "Compras de produtos", nome: "compra de produtos" },
  "compras-servicos": { tipo: "servico", titulo: "Compras de serviços", nome: "compra de serviços" },
};

export const FORMAS_COMPRA = [
  { value: "boleto", label: "Boleto" },
  { value: "pix", label: "Pix" },
  { value: "transferencia", label: "Transferência" },
  { value: "dinheiro", label: "Dinheiro" },
  { value: "cartao", label: "Cartão" },
  { value: "cheque", label: "Cheque" },
] as const;

export const LANCAMENTO_TEXTO: Record<string, string> = {
  nao: "não lança estoque nem financeiro",
  estoque_financeiro: "lança estoque e contas a pagar",
  estoque: "lança só o estoque",
  financeiro: "lança só as contas a pagar",
};

export type Linha = {
  /** identidade da linha gravada (FATOR-61C): volta ao servidor para cada linha manter o próprio custo */
  linha_id?: string;
  n_item_xml?: number;
  item_id: string;
  foto_id?: string | null;
  tipo: "produto" | "servico";
  nome: string;
  codigo: string;
  unidade: string;
  detalhes: string;
  quantidade: string;
  custo_unit: string;
  desconto: string;
  embalagem?: boolean;
  emb?: { id: string; sigla: string; fator: number };
  fatorCad?: number;
  controla_lote?: boolean;
  validade_obrigatoria?: boolean;
  lote?: LoteCampos;
  uso_consumo?: boolean;
  ativo_imobilizado?: boolean;
};

export type ParcelaF = { vencimento: string; valor: string; forma: string; desconto_pct?: string; desconto_ate?: string };
export type Pessoa = { id: string; nome: string };

/** OE-10: troca a unidade da linha (a base ou uma embalagem); o custo acompanha: custo por caixa = custo por unidade × fator. */
export const trocarUnidade = (l: Linha, e: Embalagem | undefined): Linha => {
  const antes = l.emb?.fator ?? 1;
  const depois = e ? parseNum(e.fator) : 1;
  const custo = parseNum(l.custo_unit);
  return { ...l, embalagem: false, emb: e ? { id: e.id, sigla: e.sigla, fator: depois } : undefined, custo_unit: custo ? n2(arred((custo / antes) * depois, 4)) : l.custo_unit };
};

// o serviço genérico escolhido na busca já é a marca da linha (a API decide do mesmo jeito)
export const marcaDoCodigo = (codigo: string): Pick<Linha, "uso_consumo" | "ativo_imobilizado"> =>
  codigo === "USO-CONSUMO" ? { uso_consumo: true } : codigo === "ATIVO-IMOBILIZADO" ? { ativo_imobilizado: true } : {};

// O total do item arredonda em centavos, como a API, para a soma da tela fechar com a compra.
export const sub = (l: Linha) => Math.max(0, arred((parseNum(l.quantidade) || 0) * (parseNum(l.custo_unit) || 0) - (parseNum(l.desconto) || 0)));

export const ROTULO_DIV: Record<string, string> = {
  quantidade: "quantidade",
  preco: "preço",
  item_faltando: "falta na nota",
  item_a_mais: "a mais na nota",
  recebido: "difere do recebido",
};

// COM-03: faixa de divergências entre a nota importada e o pedido de compra (pedido × nota × recebido). Só informa; não trava nada.
export function ConferenciaNotaFaixa({ c, onTrocar }: { c: Schemas["ConferenciaNota"]; onTrocar?: (pedidoId: string) => void }) {
  const tom = !c.pedido_id ? "" : c.divergencias ? "warn" : "ok";
  return (
    <div className={`note ${tom}`} data-testid="conferencia-nota">
      <div style={{ flex: 1, minWidth: 0 }}>
        <b>{c.pedido_numero ? `Conferência com o pedido nº ${c.pedido_numero}` : "Conferência com o pedido de compra"}:</b> {c.mensagem}
        {onTrocar && (c.candidatos.length > 1 || (c.candidatos.length === 1 && c.candidatos[0].id !== c.pedido_id)) && (
          <label style={{ display: "flex", flexWrap: "wrap", alignItems: "center", gap: 8, marginTop: 8, minHeight: 44 }}>
            Vincular a outro pedido
            <select value={c.pedido_id ?? ""} onChange={(e) => e.target.value && onTrocar(e.target.value)} data-testid="conferencia-trocar-pedido" style={{ minHeight: 44, fontSize: 16, maxWidth: "100%" }}>
              {!c.pedido_id && <option value="">Selecione um pedido</option>}
              {c.candidatos.map((p) => (
                <option key={p.id} value={p.id}>
                  Pedido nº {p.numero} · {dataBRd(p.data)} · {brl(p.total)} · {p.em_comum} {p.em_comum === 1 ? "item" : "itens"} em comum
                </option>
              ))}
            </select>
          </label>
        )}
        {c.linhas.length > 0 && (
          <ul style={{ listStyle: "none", margin: "8px 0 0", padding: 0, display: "grid", gap: 6 }}>
            {c.linhas.map((l, i) => (
              <li key={i} data-testid="conferencia-linha" style={{ display: "flex", flexWrap: "wrap", gap: "2px 12px", minHeight: 44, alignItems: "center" }}>
                <b style={{ flex: "1 1 160px", minWidth: 0, overflowWrap: "anywhere" }}>{l.nome}</b>
                <span className="num">pedido {l.pedido || "—"} · nota {l.nota || "—"}{parseNum(l.recebido) ? ` · recebido ${l.recebido}` : ""}</span>
                <span className="num">{l.preco_pedido ? `R$ ${n2(l.preco_pedido)}` : "—"} → {l.preco_nota ? `R$ ${n2(l.preco_nota)}` : "—"}</span>
                <span>{l.divergencias.length ? l.divergencias.map((d) => (d === "item_a_mais" && !l.item_id ? "a mais na nota (produto sem cadastro: veja abaixo)" : (ROTULO_DIV[d] ?? d))).join(", ") : l.dentro_tolerancia ? "dentro da tolerância" : "confere"}</span>
              </li>
            ))}
          </ul>
        )}
        {c.total_divergente && (
          <div className="num" style={{ marginTop: 6 }}>
            Total dos itens: pedido {brl(c.pedido_total_itens)} · nota {brl(c.nota_total_itens)}
          </div>
        )}
      </div>
    </div>
  );
}

/**
 * Unidade da linha de compra. Produto com uma só embalagem de compra (a «unidade de compra» do cadastro) segue com a caixinha
 * «Por embalagem»; com mais de uma, ou com embalagem escolhida, vira a escolha da unidade. A linha gravada mostra o fator com que
 * entrou, mesmo que o cadastro tenha mudado (fator-61).
 */
export function UnidadeDaCompra({ l, aoEscolher, aoMarcar, erro }: { l: Linha; aoEscolher: (e: Embalagem | undefined) => void; aoMarcar: (v: boolean, fator: number | undefined) => void; erro?: string }) {
  const q = useEmbalagens(l.item_id);
  const lista = embalagensDe(q.data, "compra");
  // a linha salva guarda a sigla da embalagem; o estoque conta na unidade base do cadastro (produto sem unidade: «un.»)
  const base = q.data ? q.data.unidade_sigla || "un." : l.unidade;
  // a linha em caixa sem id (do cadastro, ou de embalagem excluída) fica na caixinha: a escolha mostraria a unidade base
  const simples = !l.emb && (l.embalagem || (lista.length <= 1 && (lista.length === 0 || lista[0].padrao_compra)));
  // marcar de novo é escolher de novo: vale o fator de hoje, se o cadastro ainda tiver um
  const hojeFator = parseNum(q.data?.fator_compra);
  const marcar = hojeFator > 1 ? hojeFator : l.fatorCad;
  if (simples)
    return (
      <>
        {l.fatorCad && (
          <label className="ck">
            <input type="checkbox" checked={!!l.embalagem} onChange={(e) => aoMarcar(e.target.checked, e.target.checked ? marcar : l.fatorCad)} /> Por embalagem (com {qtd(l.embalagem ? l.fatorCad : marcar)})
          </label>
        )}
        {erro && <span className="emb-conta neg">{erro}</span>}
        {/* sem isto a falha escondia a escolha da embalagem, como se o produto não tivesse nenhuma; compacto: a célula da linha é estreita */}
        <ErroOpcoes q={q} oque={OQUE.embalagens} compacto />
      </>
    );
  return (
    <>
      <SeletorEmbalagem itemId={l.item_id} uso="compra" valor={l.emb?.id ?? ""} fator={l.emb?.fator} base={base} rotulo={l.nome} aoMudar={aoEscolher} invalido={!!erro} />
      {l.emb && (
        <span className="emb-conta" data-testid="conta-embalagem">
          {contaEmbalagem(l.emb, l.quantidade, base)} entram no estoque{parseNum(l.custo_unit) ? ` · custo unitário R$ ${numeroEntre(parseNum(l.custo_unit) / l.emb.fator, 2, 4)}` : ""}
        </span>
      )}
      {erro && <span className="emb-conta neg">{erro}</span>}
    </>
  );
}

// ---------------- Ações da lista e da página da compra ----------------

export function useComprasAcoes(rota: RotaCompra, aoLimpar?: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const { comGerente, node: gerenteNode } = useCodigoGerente();

  const { executar: excluir, ocupado: excluindo } = useAcaoUnica(async (ids: string[]) => {
    if (!(await confirm(`Excluir ${ids.length === 1 ? "a compra" : `${ids.length} compras`}?`, "O estoque lançado por elas é estornado. Esta ação não pode ser desfeita.", "Excluir", true))) return;
    try {
      const r = await api.call(api.client.POST(`/${rota}/excluir` as "/compras-produtos/excluir", { body: { ids } }));
      toast(`${contagem(r.afetados, "excluída", "excluídas")} · estoque estornado`);
      aoLimpar?.();
      qc.invalidateQueries({ queryKey: [rota] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  });

  const { executar: trocarSituacao, ocupado: trocandoSituacao } = useAcaoUnica(async (id: string, situacao_id: string, versao: string) => {
    try {
      const c = await comGerente((codigo_gerente) =>
        api.call(api.client.PUT(`/${rota}/{id}/situacao` as "/compras-produtos/{id}/situacao", { params: { path: { id } }, body: { situacao_id, versao, codigo_gerente } })),
      );
      if (!c) return;
      toast(`Situação: ${c.situacao.nome}${c.estoque_lancado ? " · estoque lançado" : ""}`);
      qc.invalidateQueries({ queryKey: [rota] });
      qc.setQueryData(["compra", id], c);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível alterar a situação."), "erro", acaoDoConflito(e));
    }
  });

  const lerXML = async (file: File) => {
    try {
      const r = await api.upload<Schemas["CompraXML"]>("/compras/xml", file);
      if (!guardarPreviaCompraXML(r, file)) {
        toast(MSG_SEM_PREVIA, "erro");
        return;
      }
      void nav({ to: "/estoque/compras-produtos/nova" });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível ler o arquivo."), "erro");
    }
  };

  return { excluir, excluindo, trocarSituacao, trocandoSituacao, lerXML, node, gerenteNode };
}

// ---------------- Hook compartilhado do formulário de compra ----------------

export function useCompraForm({ rota, id, aoLiberarSaida }: { rota: RotaCompra; id?: string; aoLiberarSaida?: () => void }) {
  // erro-silencioso: erro exibido em ErroApoio em Compras.tsx e CompraFormCelular.tsx
  const configGerais = useConfigGerais();
  const gerais = configGerais.data;
  const casasValores = gerais?.casas_valores ?? 2;
  const cfg = TIPOC[rota];
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const intencao = useIntencao(); // a compra paga no ato não se repete se a resposta se perder
  const can = useCan();
  const me = useMe();
  const custoOculto = useCustoOculto(); // custo-58: os valores não vêm; a tela devolve em branco e a API mantém o gravado
  // erro-silencioso: erro exibido em ErroApoio em Compras.tsx e CompraFormCelular.tsx
  const situacoes = useSituacoes();
  // erro-silencioso: erro exibido em ErroApoio em Compras.tsx e CompraFormCelular.tsx
  const centros = useCentros();
  // erro-silencioso: erro exibido via erroDoDetalhe + ErroCarregar em Compras.tsx e CompraFormCelular.tsx
  const existente = useQuery({ queryKey: ["compra", id], enabled: !!id, queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/compras-produtos/{id}", { params: { path: { id: id! } } })) });
  // erro-silencioso: só preenche o texto padrão das observações e a nota do custo; a API aplica a configuração na gravação
  const config = useQuery({ queryKey: ["estoque-config"], queryFn: () => api.call(api.client.GET("/estoque/configuracoes")), retry: false });
  // Prévia do próximo número; sem ela (falhou) o campo fica vazio e, sem editar, a API numera a compra na gravação (UX-24)
  const num = useQuery({ queryKey: ["numeracao"], queryFn: () => api.call(api.client.GET("/estoque/numeracao")), retry: false });
  const previaNum = num.isError && num.data === undefined ? "" : String((num.data?.compras ?? 0) + 1);

  const [recusa, setRecusa] = useState(""); // edicao-58: recusa de alteração em compra já lançada
  const [numero, setNumero] = useState("");
  const [editNum, setEditNum] = useState(false);
  const [forn, setForn] = useState<Pessoa | null>(null);
  const [cadastrandoForn, setCadastrandoForn] = useState(false); // compra de serviço: o fornecedor novo entra sem sair do formulário
  const [transp, setTransp] = useState<Pessoa | null>(null);
  const [emissao, setEmissao] = useState(hoje());
  const [situacao, setSituacao] = useState("");
  const [nfe, setNfe] = useState("");
  const [chave, setChave] = useState("");
  const [xmlImportado, setXMLImportado] = useState<Pick<Schemas["CompraXML"], "verificacao_xml" | "comprovante_xml" | "nfe_chave">>();
  const [veioDoXML, setVeioDoXML] = useState(false);
  const [cc, setCc] = useState("");
  const [linhas, setLinhas] = useState<Linha[]>([]);
  const idsLinhas = useLinhasComId();
  const [frete, setFrete] = useState("");
  const [freteSoma, setFreteSoma] = useState(true);
  const [impostos, setImpostos] = useState("");
  const [impSoma, setImpSoma] = useState(false);
  const [desc, setDesc] = useState("");
  const [descTipo, setDescTipo] = useState<"valor" | "percentual">("valor");
  const [pag, setPag] = useState<"avista" | "parcelado">("avista");
  const [venc, setVenc] = useState(hoje());
  const [forma, setForma] = useState("boleto");
  const [nParc, setNParc] = useState("3");
  const [intervalo, setIntervalo] = useState("30");
  const [parcelas, setParcelas] = useState<ParcelaF[] | null>(null); // null = geradas automaticamente
  // OE-11: condição de pagamento escolhida (gera as parcelas; o usuário ainda edita parcela a parcela)
  // erro-silencioso: erro exibido via ErroCondicoes em Compras.tsx e CompraFormCelular.tsx
  const condicoes = useCondicoes();
  const [condicaoId, setCondicaoId] = useState("");
  const [condOrigem, setCondOrigem] = useState("");
  const [condErro, setCondErro] = useState("");
  const [descAvista, setDescAvista] = useState<{ pct: string; ate: string } | null>(null);
  const editouParc = useRef(false);
  const condManual = useRef(false);
  const padraoFeito = useRef(false);
  const seqCondicao = useRef(0);
  const seqFornecedor = useRef(0);
  const [obs, setObs] = useState("");
  const [obsInt, setObsInt] = useState("");
  const [extras, setExtras] = useState<Record<string, unknown>>({});
  const [cotacao, setCotacao] = useState<string | undefined>();
  const [semVinculo, setSemVinculo] = useState<Schemas["ItemXML"][]>([]);
  const [resolvendo, setResolvendo] = useState<number | null>(null);
  const [fornXML, setFornXML] = useState<Schemas["FornecedorXML"] | null>(null);
  // COM-03: conferência da nota com o pedido de compra (só informa)
  const [conferenciaBruta, setConferencia] = useState<Schemas["ConferenciaNota"] | null>(null);
  const [fornDaNota, setFornDaNota] = useState<string | null>(null);
  // a conferência e o vínculo valem só para o fornecedor da nota: trocar o fornecedor tira a faixa e o vínculo (a importação nunca trava por isso)
  const conferencia = conferenciaBruta && forn?.id === fornDaNota ? conferenciaBruta : null;
  const trocarPedidoConferencia = async (pedidoId: string) => {
    const arq = arquivoXMLLido();
    if (!arq) return;
    try {
      const r = await api.upload<Schemas["CompraXML"]>(`/compras/xml?pedido_id=${pedidoId}`, arq);
      setConferencia(r.conferencia ?? null);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível conferir com este pedido."), "erro");
    }
  };
  const [erros, setErros] = useState<Record<string, string>>({});
  // UX-22b: as células da grade de itens marcam o erro com `input.invalid`, não com o `Field`; a embalagem, com `select.invalid` (UX-22c)
  const irParaErro = useIrParaErro(".has-error, input.invalid, select.invalid");
  // COM-02: fornecedor em espera avisa (grava depois de confirmar); bloqueado recusa
  const [confirmaEspera, setConfirmaEspera] = useState(false);
  // erro-silencioso: erro exibido via ErroOpcoes em Compras.tsx e CompraFormCelular.tsx
  const fornCompra = useQuery({ queryKey: ["fornecedor", forn?.id], enabled: !!forn, queryFn: () => api.call(api.client.GET("/fornecedores/{id}", { params: { path: { id: forn!.id } } })) });
  const compraSit = fornCompra.data?.compra_situacao ?? "liberado";
  useReiniciarAoTrocar(forn?.id, () => {
    setConfirmaEspera(false);
  });
  const [salvando, setSalvando] = useState(false);
  const [versao, setVersao] = useState<string>();
  const alterado = useRef(false);
  const [tocou, setTocou] = useState(false); // ROB-21: o `alterado` não re-renderiza; este alimenta o aviso de saída
  const alterar = <T,>(setter: (valor: T) => void) => (valor: T) => {
    alterado.current = true;
    setTocou(true);
    setter(valor);
  };

  // texto padrão das compras novas
  useEffect(() => {
    if (!id && config.data?.texto_compras && !obs) setObs(config.data.texto_compras);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- texto padrão só quando a configuração chega; não sobrescreve o que a pessoa digitou
  }, [config.data]);
  useEffect(() => {
    if (!situacao && situacoes.data && !id) setSituacao(situacoes.data.find((s) => s.padrao)?.id ?? situacoes.data[0]?.id ?? "");
  }, [situacoes.data, situacao, id]);
  // edição
  useEffect(() => {
    const d = existente.data;
    if (!d || alterado.current || (id && d.id !== id)) return;
    if (d.quantidades_ocultas) { // YT-10: conferência cega; sem ver as quantidades não dá para editar a compra
      toast("Esta compra está em conferência cega: as quantidades ficam ocultas até a gerência liberar.", "erro");
      void nav({ to: `/estoque/${rota}` });
      return;
    }
    setNumero(String(d.numero));
    setForn({ id: d.fornecedor_id, nome: d.fornecedor_nome });
    setTransp(d.transportadora_id ? { id: d.transportadora_id, nome: d.transportadora_nome } : null);
    setEmissao(d.data_emissao);
    setSituacao(d.situacao.id);
    setNfe(d.nfe_numero);
    setChave(d.nfe_chave);
    setCc(d.centro_custo_id ?? "");
    setLinhas(
      d.itens.map((it) => ({
        linha_id: it.linha_id,
        n_item_xml: it.n_item_xml ?? undefined,
        item_id: it.item_id,
        foto_id: it.foto_id,
        tipo: it.tipo as "produto",
        nome: it.nome,
        codigo: it.codigo,
        unidade: it.unidade,
        detalhes: it.detalhes,
        quantidade: quantidadeEditavel(it.quantidade),
        custo_unit: unitario(it.custo_unit),
        desconto: parseNum(it.desconto) ? n2(it.desconto) : "",
        ...(it.embalagem_id ? { emb: { id: it.embalagem_id, sigla: it.embalagem_sigla, fator: parseNum(it.fator) } } : { embalagem: parseNum(it.fator) > 1, fatorCad: parseNum(it.fator) > 1 ? parseNum(it.fator) : undefined }),
        controla_lote: it.controla_lote,
        uso_consumo: it.uso_consumo || undefined,
        ativo_imobilizado: it.ativo_imobilizado || undefined,
        lote: { lote: it.lote, validade: it.lote_validade, fabricacao: it.lote_fabricacao },
      })),
    );
    setFrete(parseNum(d.frete) ? n2(d.frete) : "");
    setFreteSoma(d.frete_soma);
    setImpostos(parseNum(d.impostos) ? n2(d.impostos) : "");
    setImpSoma(d.impostos_soma);
    setDesc(parseNum(d.desconto) ? n2(d.desconto) : "");
    setDescTipo(d.desconto_tipo as "valor");
    setPag(d.forma_pagamento as "avista");
    if (d.parcelas[0]) {
      setVenc(d.parcelas[0].vencimento);
      setForma(d.parcelas[0].forma);
    }
    editouParc.current = condManual.current = true; // a compra já tem as parcelas: só uma nova escolha da condição as refaz
    setCondicaoId(d.condicao_pagamento_id ?? "");
    setDescAvista(d.forma_pagamento !== "parcelado" && d.parcelas[0]?.desconto_pct && d.parcelas[0].desconto_ate ? { pct: d.parcelas[0].desconto_pct, ate: d.parcelas[0].desconto_ate } : null);
    setParcelas(d.forma_pagamento === "parcelado" ? d.parcelas.map((p) => ({ vencimento: p.vencimento, valor: n2(p.valor), forma: p.forma, desconto_pct: p.desconto_pct ?? undefined, desconto_ate: p.desconto_ate ?? undefined })) : null);
    setObs(d.observacoes);
    setObsInt(d.observacoes_internas);
    setExtras(d.campos_extras);
    setCotacao(d.cotacao_id ?? undefined);
    setVersao(d.atualizado_em);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- carrega a compra só quando os dados chegam; `nav`, `rota` e `toast` não podem recarregar o formulário em edição
  }, [existente.data, id]);
  // veio do "Importar XML"
  useEffect(() => {
    if (id) return;
    const x = consumirPreviaCompraXML();
    if (!x) return;
    setTocou(true);
    setVeioDoXML(true);
    setXMLImportado({ verificacao_xml: x.verificacao_xml, comprovante_xml: x.comprovante_xml, nfe_chave: x.nfe_chave });
    setNfe(x.nfe_numero);
    setChave(x.nfe_chave);
    setEmissao(x.data_emissao);
    setConferencia(x.conferencia ?? null);
    setFornDaNota(x.fornecedor.id ?? null);
    if (x.fornecedor.id) setForn({ id: x.fornecedor.id, nome: x.fornecedor.fantasia || x.fornecedor.nome });
    else setFornXML(x.fornecedor);
    if (x.transportadora_id) setTransp({ id: x.transportadora_id, nome: "Transportadora da nota" });
    setFrete(parseNum(x.frete) ? n2(x.frete) : "");
    setLinhas(
      x.itens
        .filter((i) => i.item_id)
        .map((i) => ({
          n_item_xml: i.n_item_xml || undefined,
          item_id: i.item_id!,
          foto_id: i.foto_id,
          tipo: "produto",
          nome: i.item_nome,
          codigo: i.codigo,
          unidade: i.unidade,
          ...(i.embalagem_id ? { emb: { id: i.embalagem_id, sigla: i.embalagem_sigla, fator: parseNum(i.embalagem_fator) } } : {}),
          detalhes: "",
          quantidade: quantidadeEditavel(i.quantidade),
          custo_unit: unitario(i.custo_unit),
          desconto: "",
          controla_lote: i.controla_lote,
          lote: { lote: i.lote, validade: i.validade, fabricacao: i.fabricacao },
        })),
    );
    setSemVinculo(x.itens.filter((i) => !i.item_id));
    if (x.parcelas.length > 1) {
      setPag("parcelado");
      setParcelas(x.parcelas.map((p) => ({ vencimento: p.vencimento, valor: n2(p.valor), forma: "boleto" })));
    } else if (x.parcelas[0]) setVenc(x.parcelas[0].vencimento);
    if (x.ja_importada) toast(`Atenção: esta nota já está na compra nº ${x.ja_importada}.`, "erro");
    else toast("Nota lida. Confira os itens e salve.");
    // eslint-disable-next-line react-hooks/exhaustive-deps -- lê a nota importada uma vez, na montagem
  }, []);

  const prod = linhas.map((l, i) => ({ l, i })).filter((x) => x.l.tipo === "produto");
  const serv = linhas.map((l, i) => ({ l, i })).filter((x) => x.l.tipo === "servico");
  const totalItens = linhas.reduce((s, l) => s + sub(l), 0);
  const descValor = descTipo === "percentual" ? (totalItens * (parseNum(desc) || 0)) / 100 : parseNum(desc) || 0;
  const total = arred(totalItens - descValor + (freteSoma ? parseNum(frete) || 0 : 0) + (impSoma ? parseNum(impostos) || 0 : 0));
  const geradas: ParcelaF[] = (() => {
    const n = Math.max(1, Math.min(48, Math.floor(parseNum(nParc) || 1)));
    const base = Math.floor((total / n) * 100) / 100;
    const dias = Math.max(0, Math.floor(parseNum(intervalo) || 30));
    return Array.from({ length: n }, (_, k) => ({ vencimento: dias === 30 ? somaDias(venc, 0, k) : somaDias(venc, dias * k), valor: n2(k === n - 1 ? total - base * (n - 1) : base), forma }));
  })();
  const parcelasFinal: ParcelaF[] = pag === "parcelado" ? (parcelas ?? geradas) : [{ vencimento: venc, valor: n2(total), forma, desconto_pct: descAvista?.pct, desconto_ate: descAvista?.ate }];
  const temDesc = parcelasFinal.some((p) => p.desconto_pct && p.desconto_ate);
  const aplicarCondicao = async (cid: string, origem = "") => {
    const meu = ++seqCondicao.current;
    setCondicaoId(cid);
    setCondOrigem(origem);
    setCondErro("");
    editouParc.current = false;
    if (!cid) {
      setDescAvista(null);
      setParcelas(null);
      return;
    }
    if (!(total > 0)) return;
    try {
      const r = await simularCondicao(cid, apiNum(n2(total)) ?? "", emissao);
      if (meu !== seqCondicao.current) return; // resposta atrasada de condição anterior
      if (!r.valida) {
        setCondErro(r.mensagem ?? "A condição não se aplica a este total.");
        return;
      }
      const ps: ParcelaF[] = r.parcelas.map((p) => ({ vencimento: p.vencimento, valor: n2(p.valor), forma, desconto_pct: p.desconto_pct ?? undefined, desconto_ate: p.desconto_ate ?? undefined }));
      if (ps.length === 1) {
        setPag("avista");
        setVenc(ps[0].vencimento);
        setDescAvista(ps[0].desconto_pct && ps[0].desconto_ate ? { pct: ps[0].desconto_pct, ate: ps[0].desconto_ate } : null);
        setParcelas(null);
      } else {
        setPag("parcelado");
        setDescAvista(null);
        setParcelas(ps);
      }
    } catch (e) {
      if (meu !== seqCondicao.current) return;
      setCondErro(msgErroLocal(e, "Não foi possível gerar as parcelas."));
    }
  };
  // total ou emissão mudaram: a condição escolhida (e ainda não editada à mão) refaz as parcelas
  useEffect(() => {
    if (!condicaoId || editouParc.current) return;
    const t = setTimeout(() => {
      void aplicarCondicao(condicaoId, condOrigem);
    }, 300);
    return () => {
      clearTimeout(t);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reaplica a condição só quando muda o total ou a emissão; trocar a condição já aplica na hora
  }, [total, emissao]);
  // compra nova: a condição padrão da empresa vem escolhida (a do fornecedor passa na frente)
  useEffect(() => {
    if (id || padraoFeito.current || condManual.current || !condicoes.data) return;
    padraoFeito.current = true;
    const p = condicoes.data.find((c) => c.padrao && c.ativa);
    if (p && !condicaoId) void aplicarCondicao(p.id, "Padrão da empresa");
    // eslint-disable-next-line react-hooks/exhaustive-deps -- condição padrão uma vez, quando as condições chegam
  }, [condicoes.data]);
  const somaParc = parcelasFinal.reduce((s, p) => s + (parseNum(p.valor) || 0), 0);
  const sitAtual = situacoes.data?.find((s) => s.id === situacao);

  const escolherFornecedor = (p: { id: string; nome: string }) => {
    alterar(setForn)({ id: p.id, nome: p.nome });
    const meu = ++seqFornecedor.current;
    // OE-11: condição de pagamento padrão do fornecedor
    if (!id && !condManual.current) {
      api
        .call(api.client.GET("/fornecedores/{id}", { params: { path: { id: p.id } } }))
        .then((f) => {
          if (meu !== seqFornecedor.current) return;
          if (f.condicao_pagamento_id && condicoes.data?.some((c) => c.id === f.condicao_pagamento_id)) {
            padraoFeito.current = true;
            void aplicarCondicao(f.condicao_pagamento_id, "Padrão deste fornecedor");
          }
        })
        .catch((e) => {
          if (meu === seqFornecedor.current) toast(msgFixa(e, "Não foi possível ler a condição de pagamento do fornecedor. Selecione a condição na lista."), "erro");
        });
    }
  };

  // YT-01: item da nota sem cadastro vira produto novo (dados do XML + código do fornecedor) ou é ignorado (uso e consumo: só o financeiro)
  const cadastrarDaNota = async (x: Schemas["ItemXML"], k: number) => {
    setResolvendo(k);
    try {
      const p = await api.call(api.client.POST("/produtos/da-nfe", { body: { nome: x.nome, ncm: x.ncm, cest: x.cest, unidade: x.unidade, ean: x.ean, custo: x.custo_unit, fornecedor_id: forn?.id, codigo_no_fornecedor: x.codigo } }));
      alterar(setLinhas)((ls) => [...ls, { n_item_xml: x.n_item_xml || undefined, item_id: p.id, tipo: "produto", nome: p.nome, codigo: p.codigo, unidade: p.unidade_sigla, detalhes: "", quantidade: quantidadeEditavel(x.quantidade), custo_unit: unitario(x.custo_unit), desconto: "" }]);
      setSemVinculo((l) => l.filter((_, j) => j !== k));
      qc.invalidateQueries({ queryKey: ["produtos"] }); // chave-dinamica: [rota, "lista", …] em itens/ItensLista.tsx (rota = produtos)
      toast(`Produto «${p.nome}» cadastrado e incluído na compra.`);
      return true;
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível cadastrar o produto agora."), "erro");
      return false;
    } finally {
      setResolvendo(null);
    }
  };
  const ignorarDaNota = async (x: Schemas["ItemXML"], k: number, ativo = false) => {
    setResolvendo(k);
    try {
      const { linhaDaMarca, avisoDaMarca } = await import("./MarcasDaLinha");
      const nova = await linhaDaMarca(ativo, { n_item_xml: x.n_item_xml || undefined, detalhes: x.nome.slice(0, 500), quantidade: quantidadeEditavel(x.quantidade), custo_unit: unitario(x.custo_unit), desconto: "" });
      alterar(setLinhas)((ls) => [...ls, nova]);
      setSemVinculo((l) => l.filter((_, j) => j !== k));
      toast(avisoDaMarca(ativo));
      return true;
    } catch (e) {
      toast(msgErroSimples(e, ativo ? "Não foi possível marcar o item agora." : "Não foi possível ignorar o item agora."), "erro");
      return false;
    } finally {
      setResolvendo(null);
    }
  };
  const vincularDaNota = (x: Schemas["ItemXML"], k: number, s: { id: string; foto_id?: string | null; nome: string; codigo: string; unidade_sigla: string }) => {
    alterar(setLinhas)((ls) => [...ls, { n_item_xml: x.n_item_xml || undefined, item_id: s.id, foto_id: s.foto_id, tipo: "produto", nome: s.nome, codigo: s.codigo, unidade: s.unidade_sigla, detalhes: "", quantidade: quantidadeEditavel(x.quantidade), custo_unit: unitario(x.custo_unit), desconto: "" }]);
    setSemVinculo((l) => l.filter((_, j) => j !== k));
  };
  const avisarFalha = useAvisarFalha(); // ROB-86: a API recusar o produto lido ou a carga do fornecedor avisa em vez de sumir
  const adicionar = avisarFalha(async (sug: { id: string; tipo: string; embalagem_id?: string | null }) => {
    const embId = sug.embalagem_id ?? undefined; // OE-10: o código lido era o de uma embalagem (a caixa)
    if (linhas.some((l) => l.item_id === sug.id && l.emb?.id === embId)) {
      alterar(setLinhas)((ls) => ls.map((l) => (l.item_id === sug.id && l.emb?.id === embId ? { ...l, quantidade: quantidadeEditavel((parseNum(l.quantidade) || 0) + 1) } : l)));
      return;
    }
    const p = await custoDoItem(sug.id, "compra", sug.tipo as "produto" | "servico");
    if (p.possui_variacoes) return toast("Selecione a variação do produto.", "erro");
    const custo = p.tipo === "produto" ? p.custo : p.custo_final;
    let emb: Linha["emb"];
    if (embId) {
      const e = (await api.call(api.client.GET("/produtos/{id}/embalagens", { params: { path: { id: sug.id } } }))).embalagens.find((x) => x.id === embId);
      if (e && (e.uso === "compra" || e.uso === "ambos")) emb = { id: e.id, sigla: e.sigla, fator: parseNum(e.fator) };
    }
    alterar(setLinhas)((ls) => [
      ...ls,
      {
        item_id: p.id,
        foto_id: p.foto_id,
        tipo: p.tipo as Linha["tipo"],
        nome: p.nome,
        codigo: p.codigo,
        unidade: p.unidade_sigla,
        detalhes: "",
        quantidade: "",
        custo_unit: custo ? unitario(parseNum(custo) * (emb?.fator ?? 1), casasValores) : "",
        desconto: "",
        emb,
        fatorCad: !emb && parseNum(p.fator_compra) > 1 ? parseNum(p.fator_compra) : undefined,
        controla_lote: p.controla_lote,
        validade_obrigatoria: p.validade_obrigatoria,
        ...(p.tipo === "servico" ? marcaDoCodigo(p.codigo) : {}),
      },
    ]);
  }, "Não foi possível adicionar o item.");
  const carregarDoFornecedor = avisarFalha(async () => {
    if (!forn) return toast("Selecione o fornecedor primeiro.", "erro");
    const r = await api.call(api.client.GET("/produtos/para-compra", { params: { query: { fornecedor_id: forn.id, per_page: 200, ativo: "true" } } }));
    const novos = r.items.filter((p) => !p.possui_variacoes && !linhas.some((l) => l.item_id === p.id));
    alterar(setLinhas)((ls) => [...ls, ...novos.map((p) => ({ item_id: p.id, foto_id: p.foto_id, tipo: "produto" as const, nome: p.nome, codigo: p.codigo, unidade: p.unidade_sigla, detalhes: "", quantidade: "", custo_unit: unitario(p.custo_final), desconto: "" }))]);
    toast(novos.length ? `${novos.length} ${plural(novos.length, "produto", "produtos")} de ${forn.nome} ${plural(novos.length, "carregado", "carregados")}` : "Nenhum produto novo vinculado a este fornecedor.");
  }, "Não foi possível carregar os produtos do fornecedor.");
  const cadastrarFornXML = async () => {
    if (!fornXML) return;
    try {
      const p = await api.call(
        api.client.POST("/fornecedores", { body: { tipo_pessoa: fornXML.documento.length === 11 ? "PF" : "PJ", nome: fornXML.fantasia || fornXML.nome, razao_social: fornXML.nome, documento: fornXML.documento, ie: fornXML.ie } as never }),
      );
      alterar(setForn)({ id: p.id, nome: p.nome });
      setFornXML(null);
      toast("Fornecedor cadastrado");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível cadastrar."), "erro");
    }
  };
  const setCampoLinha = (i: number, k: keyof Linha, v: string | boolean) => alterar(setLinhas)((ls) => ls.map((l, j) => (j === i ? { ...l, [k]: v } : l)));

  const salvar = async () => {
    if (id && !versao) return;
    if (!forn) {
      setErros({ fornecedor_id: "Selecione o fornecedor." });
      irParaErro();
      toast("Selecione o fornecedor.", "erro");
      return;
    }
    setSalvando(true);
    setErros({});
    setRecusa("");
    const corpo: Schemas["CompraInput"] = {
      versao,
      numero: numero && (editNum || !id) && parseNum(numero) ? parseNum(numero) : undefined,
      fornecedor_id: forn.id,
      ...(confirmaEspera ? { confirmar_fornecedor_em_espera: true } : {}),
      data_emissao: emissao,
      situacao_id: situacao || undefined,
      nfe_numero: nfe,
      nfe_chave: chave,
      comprovante_xml: xmlImportado?.nfe_chave === chave ? xmlImportado.comprovante_xml : undefined,
      centro_custo_id: cc || undefined,
      transportadora_id: transp?.id,
      frete: apiNum(frete),
      frete_soma: freteSoma,
      impostos: apiNum(impostos),
      impostos_soma: impSoma,
      desconto: apiNum(desc),
      desconto_tipo: descTipo,
      itens: linhas.map((l) => ({
        linha_id: l.linha_id,
        n_item_xml: l.n_item_xml,
        item_id: l.item_id,
        detalhes: l.detalhes,
        ...(l.uso_consumo ? { uso_consumo: true } : {}),
        ...(l.ativo_imobilizado ? { ativo_imobilizado: true } : {}),
        quantidade: apiNum(l.quantidade),
        custo_unit: apiNum(l.custo_unit),
        desconto: apiNum(l.desconto),
        ...(l.emb ? { embalagem_id: l.emb.id, fator: String(l.emb.fator) } : l.embalagem ? { em_embalagem: true, fator: String(l.fatorCad) } : {}),
        ...(l.controla_lote && l.lote ? { lote: l.lote.lote, validade: l.lote.validade || undefined, fabricacao: l.lote.fabricacao || undefined } : {}),
      })),
      forma_pagamento: pag,
      condicao_pagamento_id: condicaoId || undefined,
      // com o custo oculto o total da tela é zero: parcela vai em branco, nunca «0,00»
      parcelas: parcelasFinal.map((p) => ({ vencimento: p.vencimento, valor: custoOculto ? "" : apiNum(p.valor), forma: p.forma as "boleto", desconto_pct: p.desconto_pct, desconto_ate: p.desconto_ate })),
      observacoes: obs,
      observacoes_internas: obsInt,
      campos_extras: extras,
      cotacao_id: cotacao,
      ...(!id && conferencia?.pedido_id ? { pedido_origem_id: conferencia.pedido_id } : {}),
    };
    try {
      const c = await comGerente((codigo_gerente) =>
        id
          ? api.call(api.client.PUT(`/${rota}/{id}` as "/compras-produtos/{id}", { params: { path: { id } }, body: { ...corpo, codigo_gerente } }))
          : intencao(corpo, (chaveIdemp) => api.call(api.client.POST(`/${rota}` as "/compras-produtos", { params: { header: cabecalhoIdempotencia(chaveIdemp) }, body: { ...corpo, codigo_gerente } }))),
      );
      if (!c) return;
      qc.invalidateQueries({ queryKey: [rota] });
      qc.setQueryData(["compra", c.id], c);
      qc.invalidateQueries({ queryKey: ["posicao"] });
      toast(`Compra nº ${c.numero} salva${c.estoque_lancado ? ` · estoque lançado na ${c.loja_nome}` : ""}`);
      aoLiberarSaida?.();
      void nav({ to: `/estoque/${rota}` });
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        reverEmbalagens(qc, e.fields);
        if (temErrosDeCampo(e)) irParaErro();
        if (ehProblema(e, "aprovacao_necessaria_alteracao")) setRecusa(e.message);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
      } else toast("Não foi possível salvar agora.", "erro");
    } finally {
      setSalvando(false);
    }
  };

  // produto ou linha já marcada tem o menu das marcas. Quem não vê o custo só o tem na linha que a API completa com o XML (compra
  // nova, item da nota): nas outras a linha marcada ficaria sem valor e a gravação seria recusada
  const temMenu = (l: Linha, tipo: "produto" | "servico") => (tipo === "produto" || !!l.uso_consumo || !!l.ativo_imobilizado) && (!custoOculto || (!id && !!l.n_item_xml));

  return {
    configGerais, gerais, casasValores, cfg, can, me, custoOculto, situacoes, centros, existente, config, previaNum,
    recusa, numero, setNumero, editNum, setEditNum, forn, setForn, escolherFornecedor, cadastrandoForn, setCadastrandoForn,
    transp, setTransp, emissao, setEmissao, situacao, setSituacao, nfe, setNfe, chave, xmlImportado, veioDoXML, cc, setCc,
    linhas, setLinhas, idsLinhas, frete, setFrete, freteSoma, setFreteSoma, impostos, setImpostos, impSoma, setImpSoma,
    desc, setDesc, descTipo, setDescTipo, pag, setPag, venc, setVenc, forma, setForma, nParc, setNParc, intervalo, setIntervalo,
    parcelas, setParcelas, condicoes, condicaoId, setCondicaoId, condOrigem, condErro, descAvista, setDescAvista,
    editouParc, condManual, obs, setObs, obsInt, setObsInt, extras, setExtras, semVinculo, resolvendo, fornXML,
    conferencia, trocarPedidoConferencia, erros, confirmaEspera, setConfirmaEspera, fornCompra, compraSit,
    salvando, versao, alterado, tocou, setTocou, alterar, gerenteNode,
    prod, serv, totalItens, descValor, total, parcelasFinal, temDesc, aplicarCondicao, somaParc, sitAtual,
    cadastrarDaNota, ignorarDaNota, vincularDaNota, adicionar, carregarDoFornecedor, cadastrarFornXML, setCampoLinha, salvar, temMenu,
  };
}
