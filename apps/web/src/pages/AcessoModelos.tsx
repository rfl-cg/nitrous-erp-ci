import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../lib/erro";
import { api } from "../lib/session";
import { CorpoDaLista } from "../ui/CorpoDaLista";
import { Field, Input, Textarea, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { useCopiar } from "../ui/useCopiar";
import "./GrupoMatriz.css";
import "./AcessoPolitica.css";
import { usePerguntaNoCelular } from "./secoesNoCelular";

// Aba «Modelos» dos grupos de acesso (PERM-23, docs/modulos/permissoes-v2.md §17): o catálogo do sistema (criar um grupo a partir de um modelo,
// sem vínculo vivo), as atualizações que o modelo ganhou (aceitas item a item) e a exportação e importação de grupos em JSON.

const TIPO: Record<string, string> = { papel: "Papel", complemento: "Complemento", restricao: "Restrição" };

export function AcessoModelos() {
  const toast = useToast();
  const qc = useQueryClient();
  const modelos = useQuery({ queryKey: ["acesso-modelos"], queryFn: () => api.call(api.client.GET("/acesso/modelos")) });
  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["acesso-modelos"] });
    qc.invalidateQueries({ queryKey: ["grupos"] });
  };
  return (
    <div className="acesso-politica" data-testid="acesso-modelos">
      <p className="muted">
        Modelos prontos em linguagem de loja. Criar um grupo a partir de um modelo gera uma cópia: alterar o modelo no sistema não altera o grupo da empresa. Quando o modelo recebe novidades, a atualização aparece aqui para aceite item a item.
      </p>
      <CorpoDaLista q={modelos} oque="os modelos">
        {(modelos.data ?? []).map((m) => (
          <ModeloCartao key={m.chave} m={m} aoMudar={recarregar} aviso={toast} />
        ))}
      </CorpoDaLista>
      <ExportarImportar />
    </div>
  );
}

function ModeloCartao({ m, aoMudar, aviso }: { m: Schemas["ModeloGrupo"]; aoMudar: () => void; aviso: ReturnType<typeof useToast> }) {
  const [nome, setNome] = useState("");
  const criar = async () => {
    try {
      await api.call(api.client.POST("/acesso/modelos/{chave}/instanciar", { params: { path: { chave: m.chave } }, body: { nome: nome.trim() || undefined } }));
      setNome("");
      aoMudar();
      aviso(`Grupo criado a partir de «${m.nome}».`);
    } catch (e) {
      aviso(msgErro(e, "Não foi possível criar o grupo."), "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(criar);
  return (
    <section className="pol-cartao" aria-label={m.nome} data-testid={`modelo-${m.chave}`}>
      <div className="pol-versao-topo">
        <h3>{m.nome}</h3>
        <span className="ap-chip">{TIPO[m.tipo] ?? m.tipo}</span>
        <span className="muted">versão {m.versao}</span>
      </div>
      <p>{m.descricao}</p>
      <div className="ap-acoes">
        <Field label="Nome do grupo (opcional)">
          <Input value={nome} maxLength={80} placeholder={m.nome} onChange={(e) => setNome(e.target.value)} data-testid={`modelo-${m.chave}-nome`} />
        </Field>
        <button className="btn primary" type="button" disabled={ocupado} aria-busy={ocupado} onClick={executar} data-testid={`modelo-${m.chave}-criar`}>Criar grupo a partir do modelo</button>
      </div>
      {m.instancias.map((i) => (
        <Instancia key={i.grupo_id} i={i} aoMudar={aoMudar} aviso={aviso} />
      ))}
    </section>
  );
}

function Instancia({ i, aoMudar, aviso }: { i: Schemas["ModeloInstancia"]; aoMudar: () => void; aviso: ReturnType<typeof useToast> }) {
  const itens = [...i.novas_permissoes, ...i.novas_negadas];
  const [aceitas, setAceitas] = useState<string[]>(itens);
  const pergunta = usePerguntaNoCelular();
  const aplicar = async () => {
    if (!(await pergunta.perguntar("Atualizar o acesso deste grupo?", `A atualização do modelo muda o acesso das pessoas do grupo ${i.nome}.`, "Atualizar grupo"))) return;
    try {
      await api.call(api.client.POST("/acesso/modelos/grupos/{id}/atualizar", { params: { path: { id: i.grupo_id } }, body: { aceitar: aceitas } }));
      aoMudar();
      aviso(`Grupo «${i.nome}» atualizado.`);
    } catch (e) {
      aviso(msgErro(e, "Não foi possível atualizar o grupo."), "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(aplicar);
  return (
    <div className="pol-versao" data-testid={`modelo-grupo-${i.nome}`}>
      <b>{i.nome}</b> <span className="muted">· versão {i.versao}</span>
      {i.atualizavel && (
        <>
          <p className="muted">Novidades do modelo:</p>
          {itens.map((k, n) => (
            <label className="ck" key={k}>
              <input type="checkbox" checked={aceitas.includes(k)} onChange={(e) => setAceitas((l) => (e.target.checked ? [...l, k] : l.filter((x) => x !== k)))} aria-label={i.linhas[n]} />
              {i.linhas[n]}
            </label>
          ))}
          <div className="ap-acoes">
            <button className="btn" type="button" disabled={ocupado} aria-busy={ocupado} onClick={executar} data-testid={`modelo-grupo-${i.nome}-atualizar`}>Aplicar a atualização</button>
          </div>
          {pergunta.node}
        </>
      )}
    </div>
  );
}

function ExportarImportar() {
  const toast = useToast();
  const [copiar] = useCopiar();
  const [texto, setTexto] = useState("");
  const [previa, setPrevia] = useState<Schemas["PoliticaImportacao"] | null>(null);
  const [erro, setErro] = useState("");
  const pergunta = usePerguntaNoCelular();
  const exportar = async () => {
    try {
      const doc = await api.call(api.client.GET("/acesso/modelos/exportar", { params: { query: {} } }));
      setTexto(JSON.stringify(doc, null, 2));
      setPrevia(null);
      setErro("");
    } catch (e) {
      toast(msgErro(e, "Não foi possível exportar."), "erro");
    }
  };
  const importar = async (soPrevia: boolean) => {
    setErro("");
    let documento: Schemas["PoliticaExportada"];
    try {
      documento = JSON.parse(texto) as Schemas["PoliticaExportada"];
    } catch {
      setErro("O texto não é um JSON válido.");
      return;
    }
    try {
      if (!soPrevia && pergunta.celular) {
        // a prévia diz quais grupos já existem: são eles que têm pessoas cujo acesso muda
        const p = await api.call(api.client.POST("/acesso/modelos/importar", { body: { documento, previa: true } }));
        const afetados = p.atualizados.length ? `Muda o acesso das pessoas dos grupos: ${p.atualizados.join(", ")}.` : "Nenhum grupo existente é atualizado; só são criados grupos novos.";
        if (!(await pergunta.perguntar("Importar os grupos de acesso?", afetados, "Importar grupos"))) return;
      }
      const r = await api.call(api.client.POST("/acesso/modelos/importar", { body: { documento, previa: soPrevia } }));
      setPrevia(r);
      if (!soPrevia) toast("Grupos importados.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível importar."));
    }
  };
  const { executar: execExportar, ocupado: ocupadoExp } = useAcaoUnica(exportar);
  const { executar: execPrevia, ocupado: ocupadoPrevia } = useAcaoUnica(() => importar(true));
  const { executar: execImportar, ocupado: ocupadoImp } = useAcaoUnica(() => importar(false));
  return (
    <section className="pol-cartao" aria-label="Exportar e importar" data-testid="modelos-io">
      {pergunta.node}
      <h3>Exportar e importar grupos</h3>
      <p className="muted">O arquivo traz as chaves de permissão, sem dados de pessoas. Ao importar, chaves desconhecidas são listadas e quem importa não concede mais do que possui; grupo com o mesmo nome é atualizado.</p>
      <Field label="Arquivo (JSON)" error={erro}>
        <Textarea rows={8} value={texto} onChange={(e) => setTexto(e.target.value)} spellCheck={false} className="mono" data-testid="modelos-json" />
      </Field>
      <div className="ap-acoes">
        <button className="btn" type="button" disabled={ocupadoExp} aria-busy={ocupadoExp} onClick={execExportar} data-testid="modelos-exportar">Exportar todos os grupos</button>
        <button className="btn" type="button" disabled={!texto} onClick={() => void copiar(texto)}>Copiar</button>
        <button className="btn" type="button" disabled={!texto || ocupadoPrevia} aria-busy={ocupadoPrevia} onClick={execPrevia} data-testid="modelos-previa">Ver prévia da importação</button>
        <button className="btn primary" type="button" disabled={!texto || ocupadoImp} aria-busy={ocupadoImp} onClick={execImportar} data-testid="modelos-importar">Importar</button>
      </div>
      {previa && (
        <div data-testid="modelos-resultado">
          <p>
            {previa.previa ? "Prévia: " : "Importado: "}
            {previa.criados.length} {previa.criados.length === 1 ? "grupo novo" : "grupos novos"}, {previa.atualizados.length} {previa.atualizados.length === 1 ? "atualizado" : "atualizados"}.
          </p>
          <ul className="pol-linhas">
            {previa.diff.flatMap((d) => d.linhas).map((l) => (
              <li key={l}>{l}</li>
            ))}
            {previa.impacto.resumo.map((l) => (
              <li key={l}>{l}</li>
            ))}
          </ul>
        </div>
      )}
    </section>
  );
}
