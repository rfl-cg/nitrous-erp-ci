// Peças compartilhadas da ficha do item (computador, tablet e celular): rótulos de auditoria, exclusão e embalagens.
import { useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useRef } from "react";
import { msgErroSimples } from "../../lib/erro";
import { qtd } from "../../lib/numeros";
import { api } from "../../lib/session";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { useConfirm, useToast } from "../../ui/ui";
import { TIPOS, type TipoItemRota } from "./comum";
import { useEmbalagens } from "./embalagens";

export const ACOES_EVENTOS_ITEM: Record<string, string> = {
  criado: "Cadastrado",
  atualizado: "Dados alterados",
  excluido: "Excluído",
  foto_adicionada: "Foto adicionada",
  anexo_removido: "Foto ou anexo removido",
  preco_ajustado: "Preço ajustado em massa",
  "em_massa:ativar": "Ativado em massa",
  "em_massa:inativar": "Inativado em massa",
  "em_massa:trocar_grupo": "Grupo alterado em massa",
  "em_massa:excluir": "Excluído em massa",
  "em_massa:ajustar": "Ajustado em massa",
  fotos_ordenadas: "Ordem das fotos alterada",
  foto_alterada: "Foto alterada",
  anexo_adicionado: "Anexo adicionado",
  preco_fornecedor_definido: "Preço do fornecedor alterado",
  tags_alteradas: "Tags alteradas",
  alternativo_ligado: "Item alternativo vinculado",
  alternativo_alterado: "Item alternativo alterado",
  alternativo_removido: "Item alternativo removido",
  embalagem_criada: "Embalagem criada",
  embalagem_alterada: "Embalagem alterada",
  embalagem_removida: "Embalagem removida",
  limites_de_estoque: "Estoque mínimo e máximo definidos",
};

/** OE-10: as embalagens e os códigos de barras do produto (só leitura; a edição é no cadastro). */
export function EmbalagensDaFicha({ id, base }: { id: string; base: string }) {
  const q = useEmbalagens(id);
  const lista = q.data?.embalagens ?? [];
  // sem isto a falha escondia as embalagens, como se o produto não tivesse nenhuma (TD-ERRO-LISTAS-d)
  if (!lista.length) return <ErroOpcoes q={q} oque="as embalagens" />;
  return (
    <div style={{ marginTop: 14 }} data-testid="embalagens-da-ficha">
      <h3 style={{ margin: "0 0 8px", fontSize: 14 }}>Embalagens e códigos de barras</h3>
      <div className="table-wrap">
        <table aria-label="Embalagens e códigos de barras" className="cartoes-cel">
          <thead>
            <tr>
              <th>Embalagem</th>
              <th>Código de barras</th>
              <th className="r">Contém</th>
              <th>Uso</th>
            </tr>
          </thead>
          <tbody>
            {lista.map((e) => (
              <tr key={e.id}>
                <td data-label="Embalagem">
                  {e.nome} <span className="muted">({e.sigla})</span>
                </td>
                <td className="mono" data-label="Código de barras">{e.codigo_barras || "—"}</td>
                <td className="r num" data-label="Contém">
                  {qtd(e.fator)} {base}
                </td>
                <td data-label="Uso">{e.uso === "ambos" ? "Compra e venda" : e.uso === "compra" ? "Compra" : "Venda"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

/** Exclusão protegida contra toque duplo, usada na ficha do computador e na do celular. */
export function useExcluirItem(rota: TipoItemRota, id: string) {
  const cfg = TIPOS[rota];
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node: confirmNode } = useConfirm();
  const emAndamento = useRef(false);

  const excluir = async (nome: string) => {
    if (emAndamento.current) return;
    if (!(await confirm(`Excluir ${nome}?`, "O item deixa de aparecer nas listas, buscas e vendas. O histórico permanece armazenado.", "Excluir", true))) return;
    emAndamento.current = true;
    try {
      await api.call(api.client.DELETE(`/${rota}/{id}` as "/produtos/{id}", { params: { path: { id } } }));
      qc.invalidateQueries({ queryKey: [rota] });
      qc.invalidateQueries({ queryKey: ["total"] });
      toast(`${cfg.titulo.slice(0, -1)} excluído`);
      nav({ to: `/itens/${rota}`, replace: true });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    } finally {
      emAndamento.current = false;
    }
  };

  return { excluir, confirmNode };
}
