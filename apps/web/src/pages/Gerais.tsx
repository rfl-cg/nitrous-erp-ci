import { msgErroLocal } from "../lib/erro";
import { acaoDoConflito } from "../lib/versao-edicao";
import { useQueryClient } from "@tanstack/react-query";
import { useConfigGerais } from "../lib/gerais";
import { useState } from "react";
import { ConfigTabs } from "./Configuracoes";
import { TituloDaSecao } from "./configCabeca";
import { api, useCan } from "../lib/session";
import { DadosExemplo } from "./configurar/DadosExemplo";
import { AcessoSuporte } from "./configurar/AcessoSuporte";
import { Field, Spinner, Switch, useToast } from "../ui/ui";
import { type Schemas } from "@nitrous/api-client";
import { SemSalvarNoCelular } from "./secoesNoCelular";

const casas = [2, 3, 4, 5, 6, 7, 8, 9, 10] as const;

export function Gerais() {
  const qc = useQueryClient();
  const { data, error } = useConfigGerais();
  const [draft, setDraft] = useState<Schemas["ConfigGerais"]>();
  const toast = useToast();
  const can = useCan();
  const [saving, setSaving] = useState(false);
  const v = draft ?? data;
  if (!v) return error ? <p role="alert">Não foi possível carregar as configurações.</p> : <Spinner />;

  async function salvar() {
    if (!v) return;
    setSaving(true);
    try {
      const { atualizado_em, ...campos } = v;
      await api.call(api.client.PUT("/configuracoes/gerais", { body: { ...campos, versao: atualizado_em } }));
      await qc.invalidateQueries();
      setDraft(undefined);
      toast("Configurações salvas.");
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível salvar."), "erro", acaoDoConflito(e));
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="gerais">
      <SemSalvarNoCelular sujo={!!draft && JSON.stringify(draft) !== JSON.stringify(data)} />
      <TituloDaSecao titulo="Configurações gerais" mesa={<><header className="page-head">
        <h1>Configurações gerais</h1>
      </header>
      <ConfigTabs /></>} />
      <section className="fsec">
        <Field label="Casas decimais nos valores" hint="Preços e custos unitários.">
          <select value={v.casas_valores ?? 2} onChange={(e) => setDraft({ ...v, casas_valores: Number(e.target.value) })}>
            {casas.map((n) => <option key={n} value={n}>{n}</option>)}
          </select>
        </Field>
        <Field label="Casas decimais nas quantidades" hint="Itens de vendas, compras e estoque.">
          <select value={v.casas_quantidades ?? 3} onChange={(e) => setDraft({ ...v, casas_quantidades: Number(e.target.value) as typeof v.casas_quantidades })}>
            <option value={0}>Nenhuma</option>
            {casas.map((n) => <option key={n} value={n}>{n}</option>)}
          </select>
        </Field>
        <Field label="Registros por página">
          <select value={v.registros_por_pagina} onChange={(e) => setDraft({ ...v, registros_por_pagina: Number(e.target.value) as typeof v.registros_por_pagina })}>
            {[20, 30, 40, 50, 60, 70, 80, 90, 100].map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
        </Field>
        <div className="toggle-row">
          <div>
            <b>Bloquear CPF/CNPJ repetido</b>
            <small>Impede dois cadastros do mesmo papel com o mesmo documento.</small>
          </div>
          <Switch checked={v.bloquear_documento_repetido} onChange={(b) => setDraft({ ...v, bloquear_documento_repetido: b })} label="Bloquear CPF/CNPJ repetido" />
        </div>
        <p className="muted">O estoque de kits é configurado no cadastro de cada produto.</p>
      </section>
      {can("config.dados_exemplo|config.empresa") && (
        <section className="fsec" data-testid="gerais-dados-exemplo">
          <header>
            <h2>Dados de exemplo</h2>
            <p>Carregue uma empresa fictícia para conhecer o sistema e exclua quando desejar: são removidos apenas os registros da carga que não foram alterados.</p>
          </header>
          <DadosExemplo className="dex-plano" />
        </section>
      )}
      {can("config.empresa") && <AcessoSuporte />}
      <div className="savebar" style={{ marginLeft: 0 }}>
        <span className="muted">As alterações aplicam-se aos próximos documentos</span>
        <div className="actions">
          <button className="btn ghost" disabled={!draft} onClick={() => setDraft(undefined)}>
            Cancelar
          </button>
          <button className="btn primary" onClick={salvar} disabled={saving || !draft}>
            Salvar configurações
          </button>
        </div>
      </div>
    </div>
  );
}
