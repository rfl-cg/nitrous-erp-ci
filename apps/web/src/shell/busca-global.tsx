// Cadastros e documentos da busca global (sugestoes-63): uma consulta só, `GET /v1/busca-global`, que já devolve apenas o que a
// pessoa pode ver. Carregado quando a paleta abre, para não pesar no JS inicial.
import { AddressBook, Briefcase, FileText, HandCoins, Invoice, Package, Receipt, ShoppingCart, Tag, Truck, UsersThree, Wrench, type Icon } from "@phosphor-icons/react";
import type { components } from "@nitrous/api-client";
import type { ReactNode } from "react";
import { ehSemPermissao } from "../lib/erro";
import { brl, dataBR } from "../lib/format";
import { api } from "../lib/session";
import { soSemelhantes, tituloSemelhantes } from "../lib/trechos";
import { Sugestao } from "../ui/Sugestao";

export type Resultado = components["schemas"]["ResultadoBuscaGlobal"];
type Tipo = components["schemas"]["GrupoBuscaGlobal"]["tipo"];
type Achado = components["schemas"]["AchadoBuscaGlobal"];

type Grupo = {
  nome: string;
  /** Usado quando o documento não tem nome de cliente, fornecedor ou descrição. */
  um: string;
  icone: Icon;
  destino: (a: Achado) => string;
  /** Produto e serviço: a sugestão tem foto. */
  foto?: boolean;
  codigo?: (a: Achado) => string;
  valor?: string;
};

const numero = (a: Achado) => `Nº ${a.codigo}`;
const codigo = (a: Achado) => `Código ${a.codigo}`;

const GRUPOS: Record<Tipo, Grupo> = {
  clientes: { nome: "Clientes", um: "Cliente", icone: AddressBook, destino: (a) => `/cadastros/clientes/${a.id}`, codigo },
  fornecedores: { nome: "Fornecedores", um: "Fornecedor", icone: Truck, destino: (a) => `/cadastros/fornecedores/${a.id}`, codigo },
  produtos: { nome: "Produtos", um: "Produto", icone: Package, destino: (a) => `/itens/produtos/${a.id}`, foto: true, codigo, valor: "Preço" },
  servicos: { nome: "Serviços", um: "Serviço", icone: Wrench, destino: (a) => `/itens/servicos/${a.id}`, foto: true, codigo, valor: "Preço" },
  vendas: { nome: "Vendas", um: "Venda", icone: ShoppingCart, destino: (a) => `/vendas/${a.id}`, codigo: numero, valor: "Total" },
  orcamentos: { nome: "Orçamentos", um: "Orçamento", icone: FileText, destino: (a) => `/orcamentos/${a.id}`, codigo: numero, valor: "Total" },
  compras: { nome: "Compras", um: "Compra", icone: Tag, destino: (a) => `/estoque/compras-${a.subtipo === "servico" ? "servicos" : "produtos"}/${a.id}/editar`, codigo: numero, valor: "Total" },
  contas_receber: { nome: "Contas a receber", um: "Conta a receber", icone: HandCoins, destino: (a) => `/financeiro/contas-a-receber/${a.id}`, codigo: numero, valor: "Valor" },
  contas_pagar: { nome: "Contas a pagar", um: "Conta a pagar", icone: Receipt, destino: (a) => `/financeiro/contas-a-pagar/${a.id}`, codigo: numero, valor: "Valor" },
  notas_fiscais: { nome: "Notas fiscais", um: "Nota fiscal", icone: Invoice, destino: (a) => `/fiscal/${a.subtipo === "nfce" ? "nfce" : "nfe"}/${a.id}`, codigo: (a) => `${a.subtipo === "nfce" ? "NFC-e" : "NF-e"} ${a.codigo}`, valor: "Total" },
  notas_servico: { nome: "Notas de serviço", um: "Nota de serviço", icone: Briefcase, destino: (a) => `/fiscal/nfse/${a.id}`, codigo: numero, valor: "Total" },
  funcionarios: { nome: "Funcionários", um: "Funcionário", icone: UsersThree, destino: (a) => `/cadastros/funcionarios/${a.id}`, codigo },
};

const SEM_RESULTADO: Omit<Resultado, "q"> = { grupos: [], incompletos: [] };

/** Devolve uma lista de um resultado só, o formato que `useSugestoes` espera. */
export async function consultar(q: string, signal: AbortSignal): Promise<Resultado[]> {
  try {
    return [await api.call(api.client.GET("/busca-global", { params: { query: { q } }, signal }))];
  } catch (e) {
    // sem acesso a nenhum cadastro ou documento: a paleta segue só com as telas e as ações
    if (ehSemPermissao(e)) return [{ q, ...SEM_RESULTADO }];
    throw e;
  }
}

export type Registro = { id: string; grupo: string; label: string; icon: ReactNode; corpo: ReactNode; destino: string };

export function registros(r: Resultado, termo: string): Registro[] {
  return r.grupos.flatMap((g) => {
    const grupo = GRUPOS[g.tipo];
    if (!grupo) return [];
    const Icone = grupo.icone;
    return g.itens.map((a) => {
      const titulo = a.titulo || `${grupo.um} ${numero(a)}`;
      const valor = a.valor ?? a.valor_custo;
      const detalhe = [grupo.codigo?.(a), a.documento, a.detalhe, a.data && dataBR(a.data), a.inativo && "Cadastro inativo"].filter(Boolean).join(" · ");
      return {
        id: g.tipo + a.id,
        grupo: grupo.nome,
        label: titulo,
        icon: grupo.foto ? null : <Icone className="ic" />,
        corpo: <Sugestao q={termo} titulo={titulo} detalhe={detalhe} foto={grupo.foto ? (a.foto_id ?? null) : undefined} colunas={[!!valor && !!grupo.valor && { titulo: grupo.valor, valor: brl(valor) }]} />,
        destino: grupo.destino(a),
      };
    });
  });
}

/** Aviso acima dos resultados quando nenhum deles tem o que foi digitado. Número digitado não conta como semelhante. */
export function avisoDeSemelhantes(r: Resultado, termo: string): string | null {
  if (/\d/.test(termo)) return null;
  return soSemelhantes(termo, r.grupos.flatMap((g) => g.itens)) ? tituloSemelhantes(termo) : null;
}

/** Grupo que não respondeu não é «nada encontrado»: a pessoa precisa saber que a consulta ficou incompleta. */
export function avisoDeIncompletos(r: Resultado): string | null {
  const nomes = r.incompletos.map((t) => GRUPOS[t as Tipo]?.nome ?? t);
  return nomes.length ? `Consulta incompleta, sem resposta de: ${nomes.join(", ")}. Repita a busca.` : null;
}
