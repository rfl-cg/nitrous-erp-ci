import { Plus, Trash } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { msgErro, msgErroSimples } from "../../lib/erro";
import { useCentros } from "../../lib/listas-apoio";
import { api, useCan } from "../../lib/session";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Switch, useToast } from "../../ui/ui";

/**
 * Centros de custo (DUP-189): a lista, o formulário «Novo centro de custo», o `Switch` de ativo (com o conflito de edição) e a
 * exclusão. A API e os dados são os mesmos para o Estoque e o Financeiro; cada aba traz o próprio cabeçalho e a própria
 * permissão (`<perm>.criar` e `<perm>.excluir`, ex.: `estoque.auxiliares`). Se a API falhar, mostra o estado de erro, não o vazio.
 */
export function CentrosCusto({ perm, cabecalho, testidNome }: { perm: string; cabecalho: ReactNode; testidNome?: string }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const lista = useCentros();
  const [nome, setNome] = useState("");
  const recarregar = () => qc.invalidateQueries({ queryKey: ["centros-custo"] });
  const add = async () => {
    try {
      await api.call(api.client.POST("/centros-custo", { body: { nome } }));
      setNome("");
      recarregar();
    } catch (e) {
      toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  return (
    <div className="fsec">
      {cabecalho}
      {can(`${perm}.criar`) && (
        <form className="addrow" style={{ marginTop: 0, marginBottom: 12 }} onSubmit={(e) => (e.preventDefault(), nome.trim() && add())}>
          <input className="mini" style={{ width: 280, height: 34 }} value={nome} onChange={(e) => setNome(e.target.value)} placeholder="Novo centro de custo" aria-label="Novo centro de custo" data-testid={testidNome} />
          <button className="btn" disabled={!nome.trim()}>
            <Plus className="ic" />
            Adicionar
          </button>
        </form>
      )}
      {estadoDaLista(lista, false) === "erro" ? (
        <ErroCarregar q={lista} oque="os centros de custo" />
      ) : (lista.data ?? []).length === 0 ? (
        <Empty title="Nenhum centro de custo" />
      ) : (
        <TabelaResponsiva rotulo="Centros de custo" semEnvoltorioDesktop><table>
          <tbody>
            {lista.data?.map((c) => (
              <tr key={c.id}>
                <td>{c.nome}</td>
                <td>
                  <Switch
                    checked={c.ativo}
                    label={`${c.nome} ativo`}
                    onChange={async (v) => {
                      try {
                        await api.call(api.client.PUT("/centros-custo/{id}", { params: { path: { id: c.id } }, body: { nome: c.nome, ativo: v, versao: c.atualizado_em } }));
                        recarregar();
                      } catch (e) {
                        toast(msgErroSimples(e, "Não foi possível salvar."), "erro", acaoDoConflito(e, recarregar));
                      }
                    }}
                  />
                </td>
                <td className="r">
                  {can(`${perm}.excluir`) && (
                    <button
                      className="icon-btn rm"
                      aria-label={`Excluir ${c.nome}`}
                      onClick={async () => {
                        try {
                          await api.call(api.client.DELETE("/centros-custo/{id}", { params: { path: { id: c.id } } }));
                          recarregar();
                        } catch (e) {
                          toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
                        }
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
      )}
    </div>
  );
}
