// Regras e consultas compartilhadas de «Clientes inativos» (computador/tablet e celular).
import type { Schemas } from "@nitrous/api-client";
import { msgErroSimples } from "../../lib/erro";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { salvarArquivo } from "../../lib/format";
import { useFuncionarios, useLojas } from "../../lib/listas-apoio";
import { numeroAte } from "../../lib/numeros";
import { api, useCan, usePodeImprimir } from "../../lib/session";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { useExportacao } from "../../ui/useExportacao";
import { useToast } from "../../ui/ui";

export const ID_INATIVOS = "clientes-inativos";
export const PADRAO_INATIVOS = { dias_inativo: "60", loja_id: "todas", vendedor_id: "", minimo_compras: "2" };
export const FAIXAS_INATIVOS = ["30", "60", "90"] as const;
export const POR_PAGINA_INATIVOS = 25;
export const MENSAGEM_WHATSAPP_INATIVOS = "Olá! Podemos ajudar com o seu próximo pedido?";
export const decimalInativos = (valor: string, casas = 1) => numeroAte(Number(valor), casas);
export const totalClientes = (n: number) => `${n} ${n === 1 ? "cliente" : "clientes"}`;

export const COLUNAS_INATIVOS = [
  { id: "cliente", label: "Cliente" },
  { id: "ultima_compra", label: "Última compra" },
  { id: "ticket", label: "Ticket médio" },
  { id: "intervalo", label: "Frequência anterior" },
  { id: "perdido", label: "Receita não realizada" },
  { id: "acoes", label: "Ações" },
];

export type OrdenacaoInativos = { campo: string; ordem: "asc" | "desc" };
export type ResultadoInativos = Schemas["RelatorioResultado"];

export function useClientesInativos() {
  const can = useCan();
  const podeImp = usePodeImprimir()("cadastros.clientes");
  const toast = useToast();
  const { baixar, baixando, node: exportacaoNode, imprimir: autorizarImpressao, marca } = useExportacao();
  // erro-silencioso: as duas vistas da tela mostram a falha desta consulta (ErroApoio, ErroOpcoes ou ErroCarregar)
  const lojas = useLojas();
  // erro-silencioso: as duas vistas da tela mostram a falha desta consulta (ErroApoio, ErroOpcoes ou ErroCarregar)
  const vendedores = useFuncionarios({ enabled: can("cadastros.funcionarios.ver") });

  const [filtros, setFiltros] = useEstadoDaTela("rel:inativos:filtros", PADRAO_INATIVOS);
  const [rascunho, setRascunho] = useEstadoDaTela("rel:inativos:rascunho", PADRAO_INATIVOS);
  const [personalizado, setPersonalizado] = useEstadoDaTela("rel:inativos:personalizado", false);
  const [ordem, setOrdem] = useEstadoDaTela<OrdenacaoInativos>("rel:inativos:ordem", { campo: "ultima_compra", ordem: "asc" });

  const consulta = { ...filtros, sort: ordem.campo, order: ordem.ordem };
  const resultado = useListaPaginada(
    ["relatorios", ID_INATIVOS, consulta],
    (page, per_page): Promise<ResultadoInativos> =>
      api.call(api.client.GET("/relatorios/{id}", { params: { path: { id: ID_INATIVOS }, query: { ...consulta, page, per_page } } })),
    { porPagina: POR_PAGINA_INATIVOS, retry: false },
  );

  const paginadas = resultado.paginas;
  const r = paginadas[0];
  const mostrados = paginadas.reduce((n, p) => n + (p.blocos[0]?.linhas.length ?? 0), 0);
  const resumo = r?.inativos;
  const atualizar = (id: keyof typeof PADRAO_INATIVOS, valor: string) => setRascunho((f) => ({ ...f, [id]: valor }));
  const aplicar = (f = rascunho) => {
    setFiltros(f);
  };
  const limpar = () => {
    setRascunho(PADRAO_INATIVOS);
    setPersonalizado(false);
    aplicar(PADRAO_INATIVOS);
  };

  const exportar = (formato: "xlsx" | "csv") =>
    baixar(`/relatorios/${ID_INATIVOS}/exportar?${new URLSearchParams({ ...consulta, formato })}`, { falha: "Não foi possível preparar o arquivo." });

  const imprimir = () => {
    if (!r?.impressao_controlada) return window.print();
    const params = new URLSearchParams(consulta);
    void autorizarImpressao(`/relatorios/${ID_INATIVOS}/impressao?${params}`, { pedir: `/relatorios/${ID_INATIVOS}/aprovacao?${params}` });
  };

  async function enviarLista() {
    try {
      const params = new URLSearchParams({
        ...consulta,
        formato: "csv",
        colunas: "cliente,telefone,cidade,loja,vendedor,ultima_compra,ticket,intervalo,perdido,dias,compras",
      });
      // baixar:ok fica fora do useExportacao: compartilha pelo navigator.share e só cai para salvar o arquivo
      const { blob } = await api.download(`/relatorios/${ID_INATIVOS}/exportar?${params}`);
      const arquivo = new File([blob], "lista-de-visitas.csv", { type: blob.type || "text/csv" });
      if (navigator.canShare?.({ files: [arquivo] })) {
        try {
          await navigator.share({ files: [arquivo], title: "Lista de visitas" });
          return;
        } catch (e) {
          if (e instanceof DOMException && e.name === "AbortError") return;
        }
      }
      salvarArquivo(arquivo, arquivo.name);
      toast("Lista de visitas baixada para compartilhar com o vendedor.");
    } catch (e) {
      if (e instanceof DOMException && e.name === "AbortError") return;
      toast(msgErroSimples(e, "Não foi possível preparar o arquivo."), "erro");
    }
  }

  return {
    falhou: resultado.isError,
    podeImp,
    toast,
    baixando,
    exportacaoNode,
    marca,
    lojas,
    vendedores,
    filtros,
    rascunho,
    setRascunho,
    personalizado,
    setPersonalizado,
    ordem,
    setOrdem,
    resultado,
    paginadas,
    r,
    mostrados,
    resumo,
    atualizar,
    aplicar,
    limpar,
    exportar,
    imprimir,
    enviarLista,
  };
}
