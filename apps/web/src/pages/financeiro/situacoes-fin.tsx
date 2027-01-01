// Situações do lançamento: um só módulo para as duas vistas de Cadastros do financeiro.
import type { Schemas } from "@nitrous/api-client";
import { api } from "../../lib/session";
import { Field, Select } from "../../ui/ui";
import { CampoCor, CampoNome, colunaEdicao, GruposBloqueados, type ModuloSituacoes } from "../situacoes/SituacoesAuxiliar";
import { SIM_NAO_OPT } from "./auxiliares-regras";
import { useFinSituacoes } from "./comum";

type SitEdit = Schemas["FinSituacaoInput"] & { id?: string };
const situacaoParaEditor = (s: Schemas["FinSituacao"]): SitEdit => ({ versao: s.atualizado_em, id: s.id, nome: s.nome, cor: s.cor, quitado: s.quitado, padrao: s.padrao, permite_edicao: s.permite_edicao, exibir_listagem: s.exibir_listagem, grupos_bloqueados: s.grupos_bloqueados });
const novaSituacao = (): SitEdit => ({ nome: "", cor: "cinza", quitado: false, padrao: false, permite_edicao: true, exibir_listagem: true, grupos_bloqueados: [] });

/**
 * A tela de situações do lançamento (computador, tablet e celular). Só a grade do formulário muda por vista:
 * `grade` é a classe do formulário e `largo`, a do campo que ocupa a linha inteira.
 */
export function useModuloSituacoesFin(grade: string, largo: string): ModuloSituacoes<Schemas["FinSituacao"], SitEdit> {
  // erro-silencioso: o erro da lista sai no CorpoDaLista e no AvisoAtualizar de SituacoesAuxiliar (DUP-225)
  const lista = useFinSituacoes();
  const modulo: ModuloSituacoes<Schemas["FinSituacao"], SitEdit> = {
    permissao: "financeiro.auxiliares",
    lista,
    chaveConsulta: ["fin-situacoes"],
    paraEditor: situacaoParaEditor,
    nova: novaSituacao,
    ordenar: (corpo) => api.call(api.client.PUT("/financeiro/situacoes/ordem", { body: corpo })),
    criar: (body) => api.call(api.client.POST("/financeiro/situacoes", { body })),
    atualizar: (id, body) => api.call(api.client.PUT("/financeiro/situacoes/{id}", { params: { path: { id } }, body })),
    excluir: (s) => api.call(api.client.DELETE("/financeiro/situacoes/{id}", { params: { path: { id: s.id } } })),
    cabecalho: { titulo: "Situações do lançamento", texto: "Cada receita ou despesa recebe uma situação, que define se ela está quitada ou pendente. Arraste as linhas para definir a ordem. Atrasado e Parcial não são situações: são calculados pelo vencimento e pelas baixas.", testidNova: "nova-situacao-fin" },
    colunas: [{ cab: "Lançamento", cel: (s) => (s.quitado ? "Quitado" : "Pendente") }, colunaEdicao("Bloqueia")],
    etiquetaPadrao: (s) => s.sistema,
    podeExcluir: (s) => !s.sistema,
    confirmarExclusao: (s) => ({ titulo: `Excluir ${s.nome}?`, texto: "Situações de fábrica, a padrão e as que têm lançamentos não podem ser excluídas." }),
    modal: { titulo: (e) => (e.id ? "Editar situação" : "Nova situação"), salvar: (e) => (e.id ? "Atualizar" : "Cadastrar") },
    corpo: ({ edit, alterar, erros, grupos, podeGrupos }) => (
      <div className={grade}>
        <CampoNome edit={edit} alterar={alterar} erros={erros} enxuto />
        <CampoCor edit={edit} alterar={alterar} enxuto />
        <Field label="Confirmar lançamento" hint="Sim deixa o lançamento quitado; não, pendente" error={erros.quitado}>
          <Select value={edit.quitado ? "1" : "0"} onChange={(e) => alterar({ ...edit, quitado: e.target.value === "1" })} options={[{ value: "0", label: "Não (pendente)" }, { value: "1", label: "Sim (quitado)" }]} />
        </Field>
        <Field label="Padrão" hint="Pendente: sugerida em todo lançamento novo" error={erros.padrao}>
          <Select value={edit.padrao ? "1" : "0"} onChange={(e) => alterar({ ...edit, padrao: e.target.value === "1" })} options={[{ value: "0", label: "Não" }, { value: "1", label: "Sim" }]} />
        </Field>
        <Field label="Permite edição" hint="Se não, o lançamento nesta situação fica bloqueado">
          <Select value={edit.permite_edicao === false ? "0" : "1"} onChange={(e) => alterar({ ...edit, permite_edicao: e.target.value === "1" })} options={SIM_NAO_OPT} />
        </Field>
        <Field label="Exibir na listagem" hint="Se não, os lançamentos nesta situação não aparecem na lista">
          <Select value={edit.exibir_listagem === false ? "0" : "1"} onChange={(e) => alterar({ ...edit, exibir_listagem: e.target.value === "1" })} options={SIM_NAO_OPT} />
        </Field>
        {podeGrupos && (
          <div className={largo}>
            <span>Bloqueie grupos de usuários nesta situação</span>
            <GruposBloqueados edit={edit} alterar={alterar} grupos={grupos} comMoldura />
          </div>
        )}
      </div>
    ),
  };
  return modulo;
}
