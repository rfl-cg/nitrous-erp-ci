// CEL-01: cadastros e documentos da busca no celular, por `GET /v1/busca-global` (que só devolve o que a pessoa pode ver).
// Os produtos vêm de `/produtos`, para saírem com foto e estoque. COSTURA: quando o pacote sugestoes-63 entrar, o
// `shell/busca-global.tsx` dele responde por isto também no celular e este arquivo sai.
import { AddressBook, Briefcase, FileText, HandCoins, Invoice, Receipt, ShoppingCart, Tag, Truck, UsersThree, Wrench, type Icon } from "@phosphor-icons/react";
import type { components } from "@nitrous/api-client";
import type { ReactNode } from "react";
import { ehSemPermissao } from "../../lib/erro";
import { brl, dataBR } from "../../lib/format";
import { comUnidade, qtd } from "../../lib/numeros";
import { api } from "../../lib/session";
import { LinhaProduto } from "../../ui/LinhaProduto";

type Tipo = components["schemas"]["GrupoBuscaGlobal"]["tipo"];
type Achado = components["schemas"]["AchadoBuscaGlobal"];

export type Registro = { id: string; grupo: string; label: string; icon: ReactNode; corpo: ReactNode; destino: string };

const GRUPOS: Record<Exclude<Tipo, "produtos">, { nome: string; um: string; icone: Icon; destino: (a: Achado) => string }> = {
  clientes: { nome: "Clientes", um: "Cliente", icone: AddressBook, destino: (a) => `/cadastros/clientes/${a.id}` },
  fornecedores: { nome: "Fornecedores", um: "Fornecedor", icone: Truck, destino: (a) => `/cadastros/fornecedores/${a.id}` },
  servicos: { nome: "Serviços", um: "Serviço", icone: Wrench, destino: (a) => `/itens/servicos/${a.id}` },
  vendas: { nome: "Vendas", um: "Venda", icone: ShoppingCart, destino: (a) => `/vendas/${a.id}` },
  orcamentos: { nome: "Orçamentos", um: "Orçamento", icone: FileText, destino: (a) => `/orcamentos/${a.id}` },
  compras: { nome: "Compras", um: "Compra", icone: Tag, destino: (a) => `/estoque/compras-${a.subtipo === "servico" ? "servicos" : "produtos"}/${a.id}/editar` },
  contas_receber: { nome: "Contas a receber", um: "Conta a receber", icone: HandCoins, destino: (a) => `/financeiro/contas-a-receber/${a.id}` },
  contas_pagar: { nome: "Contas a pagar", um: "Conta a pagar", icone: Receipt, destino: (a) => `/financeiro/contas-a-pagar/${a.id}` },
  notas_fiscais: { nome: "Notas fiscais", um: "Nota fiscal", icone: Invoice, destino: (a) => `/fiscal/${a.subtipo === "nfce" ? "nfce" : "nfe"}/${a.id}` },
  notas_servico: { nome: "Notas de serviço", um: "Nota de serviço", icone: Briefcase, destino: (a) => `/fiscal/nfse/${a.id}` },
  funcionarios: { nome: "Funcionários", um: "Funcionário", icone: UsersThree, destino: (a) => `/cadastros/funcionarios/${a.id}` },
};

async function documentos(q: string, signal: AbortSignal): Promise<Registro[]> {
  let resposta: components["schemas"]["ResultadoBuscaGlobal"];
  try {
    resposta = await api.call(api.client.GET("/busca-global", { params: { query: { q } }, signal }));
  } catch (e) {
    if (ehSemPermissao(e)) return [];
    throw e;
  }
  return resposta.grupos.flatMap((g) => {
    if (g.tipo === "produtos") return [];
    const grupo = GRUPOS[g.tipo];
    if (!grupo) return [];
    const Icone = grupo.icone;
    return g.itens.map((a) => {
      const titulo = a.titulo || `${grupo.um} Nº ${a.codigo}`;
      const valor = a.valor ?? a.valor_custo;
      const detalhe = [a.codigo && `Nº ${a.codigo}`, a.documento, a.detalhe, a.data && dataBR(a.data), a.inativo && "Cadastro inativo"].filter(Boolean).join(" · ");
      return {
        id: g.tipo + a.id,
        grupo: grupo.nome,
        label: titulo,
        icon: <Icone className="ic" />,
        corpo: (
          <span className="cmdk-reg">
            <span className="cmdk-reg-texto">
              <span>{titulo}</span>
              {detalhe && <small>{detalhe}</small>}
            </span>
            {valor && <b className="num">{brl(valor)}</b>}
          </span>
        ),
        destino: grupo.destino(a),
      };
    });
  });
}

async function produtos(q: string, signal: AbortSignal): Promise<Registro[]> {
  const pagina = await api.call(api.client.GET("/produtos", { params: { query: { q, per_page: 5 } }, signal }));
  return pagina.items.map((p) => ({
    id: "produtos" + p.id,
    grupo: "Produtos",
    label: p.nome,
    icon: null,
    corpo: (
      <LinhaProduto
        como="div"
        foto={p.foto_id}
        nome={p.nome}
        colunas={[
          { titulo: "Código", valor: p.codigo },
          { titulo: "Estoque", valor: comUnidade(qtd(p.estoque), p.unidade_sigla) },
          { titulo: "Preço", valor: brl(p.valor_venda) },
        ]}
      />
    ),
    destino: `/itens/produtos/${p.id}`,
  }));
}

export async function consultarRegistros(q: string, signal: AbortSignal, veProdutos: boolean): Promise<Registro[]> {
  const [docs, prods] = await Promise.all([documentos(q, signal), veProdutos ? produtos(q, signal) : []]);
  return [...docs, ...prods];
}
