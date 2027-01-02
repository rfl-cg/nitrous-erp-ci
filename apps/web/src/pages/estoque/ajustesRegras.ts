// Regras dos ajustes de estoque, as mesmas no computador e no celular (CEL-12). O estado mora no `EstadoDaTela` para
// sobreviver à troca de vista (aparelho girado, janela estreitada).
import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { erroDoDetalhe } from "../../ui/ErroCarregar";
import { msgCampos, msgErroSimples, msgFixa } from "../../lib/erro";
import { plural } from "../../lib/format";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { apiNum, parseNum, virgula } from "../../lib/numeros";
import { api, useMe } from "../../lib/session";
import { useConfirm, useToast } from "../../ui/ui";
import { corpoLinhasQtd, custoDoItem, type LinhaQtd, type Periodo } from "./comum";

/** Filtros, detalhe aberto e «Zerar estoque…» da lista. */
export function useAjustesLista(inicial: { periodo: () => Periodo; loja: () => string; tipo: () => string; aberto: () => string | null }) {
  const me = useMe();
  const qc = useQueryClient();
  const toast = useToast();
  const [periodo, setPeriodo] = useEstadoDaTela<Periodo>("ajustes:periodo", inicial.periodo);
  const [lojaId, setLojaId] = useEstadoDaTela("ajustes:loja", inicial.loja);
  const [tipo, setTipo] = useEstadoDaTela("ajustes:tipo", inicial.tipo);
  const [aberto, setAberto] = useEstadoDaTela<string | null>("ajustes:aberto", inicial.aberto);
  const [zerar, setZerar] = useEstadoDaTela("ajustes:zerar", false);
  const [obsZerar, setObsZerar] = useEstadoDaTela("ajustes:zerar-obs", "");
  const loja = lojaId || me.data?.loja_atual?.id || "";
  const det = useQuery({ queryKey: ["ajuste", aberto], enabled: !!aberto, queryFn: () => api.call(api.client.GET("/ajustes-estoque/{id}", { params: { path: { id: aberto! } } })) });
  const { executar: fazerZerar, ocupado: zerando } = useAcaoUnicaDaTela("ajuste-zerar", async (aoZerar?: () => void) => {
    try {
      const a = await api.call(api.client.POST("/ajustes-estoque/zerar", { body: { observacoes: obsZerar } }));
      toast(`Ajuste nº ${a.numero} criado · ${a.qtd_itens} ${plural(a.qtd_itens, "produto zerado", "produtos zerados")}`);
      setZerar(false);
      aoZerar?.();
      void qc.invalidateQueries({ queryKey: ["ajustes"] });
      void qc.invalidateQueries({ queryKey: ["ajustes-cel"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível zerar agora."), "erro");
    }
  });
  return { periodo, setPeriodo, lojaId, setLojaId, tipo, setTipo, aberto, setAberto, zerar, setZerar, obsZerar, setObsZerar, loja, det, falhaDetalhe: erroDoDetalhe(det), fazerZerar, zerando };
}

/**
 * Formulário de novo ajuste. `qtdNova` é a quantidade de um produto recém-incluído: vazia no computador (a pessoa digita na
 * tabela) e «1» no celular (o controle «− Q +» parte de uma unidade, como uma leitura de código).
 */
export function useAjusteForm(qtdNova: "" | "1", protegido = false) {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const { confirm, node: confirmNode } = useConfirm();
  // ROB-56: sujo = alguém digitou ou escolheu algo (onInput da tela e as ações sem «input»); o ajuste que chega preenchido pelo link da Integridade não conta
  const [tocou, setTocou] = useEstadoDaTela("ajuste:tocou", false);
  const [salvo, setSalvo] = useEstadoDaTela("ajuste:salvo", false); // gravado: a vista que estiver aberta não pergunta ao sair
  const [tipo, setTipo] = useEstadoDaTela<"entrada" | "saida">("ajuste:tipo", "entrada");
  const [linhas, setLinhas] = useEstadoDaTela<LinhaQtd[]>("ajuste:linhas", []);
  const [frete, setFrete] = useEstadoDaTela("ajuste:frete", "");
  const [obs, setObs] = useEstadoDaTela("ajuste:obs", "");
  const [motivo, setMotivo] = useEstadoDaTela("ajuste:motivo", "");
  const [correcaoIntegridade, setCorrecaoIntegridade] = useEstadoDaTela("ajuste:integridade", false); // EST-03: veio do «Gerar ajuste» da Integridade do estoque
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("ajuste:erros", {});
  const intencao = useIntencaoDaTela("ajuste");
  const loja = me.data?.loja_atual?.id;
  // erro-silencioso: erro exibido via ErroOpcoes em Ajustes.tsx e celular/AjusteFormCelular.tsx
  const motivos = useQuery({ queryKey: ["motivos-perda-estoque"], queryFn: () => api.call(api.client.GET("/motivos-perda-estoque")), retry: false });
  // erro-silencioso: o «nº» no título é só uma prévia; o número sai na gravação e o formulário funciona sem ele
  const num = useQuery({ queryKey: ["numeracao"], queryFn: () => api.call(api.client.GET("/estoque/numeracao")), retry: false });

  const adicionar = async (id: string, qtdInicial: string = qtdNova) => {
    const somar = () =>
      setLinhas((ls) => ls.map((l) => (l.item_id === id ? { ...l, quantidade: virgula(String((parseNum(l.quantidade) || 0) + 1)), lotes_saida: undefined } : l)));
    if (linhas.some((l) => l.item_id === id)) return somar();
    const p = await custoDoItem(id, "ajuste");
    if (p.possui_variacoes) return toast("Selecione a variação do produto (busque pelo nome da variação).", "erro");
    const saldo = p.lojas.find((l) => l.loja_id === loja)?.atual ?? "0";
    setLinhas((ls) => [...ls, { item_id: p.id, foto_id: p.foto_id, nome: p.nome, codigo: p.codigo, unidade: p.unidade_sigla, saldo, quantidade: qtdInicial, custo: p.custo_final ?? "", controla_lote: p.controla_lote, validade_obrigatoria: p.validade_obrigatoria }]);
  };

  // lê o link uma vez, quando a loja fica pronta (trocar de vista não lê de novo)
  useReiniciarNaTela("ajuste-link", loja ?? "", () => {
    const q = new URLSearchParams(location.search);
    const item = q.get("item");
    // EST-03: «Gerar ajuste» do relatório Integridade do estoque abre este formulário já preenchido; quem confirma é a pessoa
    if (item && q.get("integridade") === "1") setCorrecaoIntegridade(true);
    if (item && q.get("tipo") === "saida") setTipo("saida");
    if (item && q.get("obs")) setObs(q.get("obs")!.slice(0, 2000));
    const qtd = q.get("qtd") ?? "";
    if (item && loja) adicionar(item, /^\d+([.,]\d{1,3})?$/.test(qtd) ? qtd : qtdNova).catch((e) => toast(msgFixa(e, "Não foi possível carregar o item do link. Selecione o item na lista."), "erro"));
  });

  const trocarTipo = async (t: "entrada" | "saida") => {
    if (t === tipo) return;
    if (linhas.length && !(await confirm("Alterar o tipo do ajuste?", "A lista de produtos será limpa.", "Alterar e limpar", false, undefined, protegido))) return;
    setTocou(true);
    setTipo(t);
    setMotivo("");
    setLinhas([]);
  };

  const totalItens = linhas.reduce((s, l) => s + (parseNum(l.quantidade) || 0) * (parseNum(l.custo) || 0), 0);
  const total = totalItens + (parseNum(frete) || 0);

  /** `depois` roda ao terminar, com ou sem erro (o celular fecha a folha de confirmação). */
  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela("ajuste", async (depois?: () => void) => {
    setErros({});
    try {
      const itensCorpo = corpoLinhasQtd(linhas, tipo);
      // OE-09: saída com motivo é uma perda (origem própria no razão); sem motivo segue como ajuste comum
      const a =
        tipo === "saida" && motivo
          ? await (async () => {
              const body = { motivo_id: motivo, observacoes: obs, itens: itensCorpo };
              return intencao(body, (chave) => api.call(api.client.POST("/ajustes-estoque/perdas", { params: { header: cabecalhoIdempotencia(chave) }, body })));
            })()
          : await (async () => {
              const body = { tipo, frete: apiNum(frete), observacoes: obs, itens: itensCorpo, ...(correcaoIntegridade && !motivo ? { correcao_integridade: true } : {}) };
              return intencao(body, (chave) => api.call(api.client.POST("/ajustes-estoque", { params: { header: cabecalhoIdempotencia(chave) }, body })));
            })();
      toast(`Ajuste nº ${a.numero} salvo · estoque atualizado`);
      depois?.();
      setSalvo(true);
      // quem salvou pode ter sido a vista anterior: a guarda da vista atual não deve perguntar.
      // Se a pessoa já saiu do formulário, vale a guarda da tela em que ela está.
      void nav({ to: "/estoque/ajustes", ignoreBlocker: window.location.pathname === "/estoque/ajustes/novo" });
    } catch (e) {
      depois?.();
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro");
      } else toast("Não foi possível salvar agora.", "erro");
    } finally {
      // também no erro: a resposta pode ter se perdido depois de o ajuste ser gravado
      for (const queryKey of [["ajustes"], ["ajustes-cel"], ["posicao"], ["movimentacoes-estoque-cel"]]) void qc.invalidateQueries({ queryKey });
    }
  });

  return { me, confirmNode, sujo: tocou && !salvo, setTocou, tipo, trocarTipo, linhas, setLinhas, frete, setFrete, obs, setObs, motivo, setMotivo, erros, motivos, num, adicionar, total, salvar, salvando };
}
