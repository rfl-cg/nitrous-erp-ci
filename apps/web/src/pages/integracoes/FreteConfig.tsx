import { msgErro } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api } from "../../lib/session";
import { Button, Field, Input, useToast } from "../../ui/ui";
import { digits } from "../../lib/format";

// CON-03a/03b: serviços (Correios) ou modalidades (Jadlog) que a empresa quer cotar. Um só editor para os provedores de frete: fica
// na gaveta da Central, por conexão; o service guarda em integracoes_conexoes.config e o frete.Service cota só estes. Sem
// configuração valem os padrão de cada provedor (os mesmos do servidor).

type Servico = { codigo: string; nome: string };

export type PerfilFrete = {
  chave: "servicos" | "modalidades";
  prefixo: string; // data-testid: «correios» → correios-servicos, correios-cod…
  titulo: string;
  item: string; // «Serviço», «Modalidade»
  opcoes: Servico[]; // as caixas de marcar
  padrao: Servico[]; // o que vale sem configuração (subconjunto das opções)
  codigo: RegExp;
  tamanho: number;
  rotuloCodigo: string;
  dicaCodigo: string;
  salvo: string;
  dicaFinal: string;
};

export const CORREIOS: PerfilFrete = {
  chave: "servicos", prefixo: "correios", titulo: "Serviços cotados", item: "Serviço",
  opcoes: [{ codigo: "03298", nome: "PAC" }, { codigo: "03220", nome: "SEDEX" }],
  padrao: [{ codigo: "03298", nome: "PAC" }, { codigo: "03220", nome: "SEDEX" }],
  codigo: /^\d{5}$/, tamanho: 5, rotuloCodigo: "Código do serviço do contrato", dicaCodigo: "5 números, como no seu contrato (ex.: 03050).",
  salvo: "Serviços dos Correios salvos.",
  dicaFinal: "Apenas os serviços marcados aparecem em «Cotar frete». Os códigos do contrato são fornecidos pelo seu representante dos Correios.",
};

export const JADLOG: PerfilFrete = {
  chave: "modalidades", prefixo: "jadlog", titulo: "Modalidades cotadas", item: "Modalidade",
  opcoes: [{ codigo: "3", nome: ".Package" }, { codigo: "0", nome: "Expresso" }, { codigo: "4", nome: "Rodoviário" }, { codigo: "5", nome: "Econômico" }, { codigo: "9", nome: ".Com" }],
  padrao: [{ codigo: "3", nome: ".Package" }, { codigo: "0", nome: "Expresso" }],
  codigo: /^\d{1,2}$/, tamanho: 2, rotuloCodigo: "Código de outra modalidade do contrato", dicaCodigo: "1 ou 2 números, como na tabela de modalidades da Jadlog.",
  salvo: "Modalidades da Jadlog salvas.",
  dicaFinal: "Apenas as modalidades marcadas aparecem em «Cotar frete», e somente as incluídas no seu contrato com a Jadlog retornam cotação.",
};

function lerLista(p: PerfilFrete, cfg: Schemas["IntegConexao"]["config"]): Servico[] {
  const l = (cfg as Record<string, Servico[] | undefined> | undefined)?.[p.chave];
  return Array.isArray(l) && l.length > 0 ? l.map((s) => ({ codigo: String(s.codigo), nome: String(s.nome ?? "") })) : p.padrao;
}

export function FreteConfig({ perfil: P, conexao, pode }: { perfil: PerfilFrete; conexao: Schemas["IntegConexao"]; pode: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const inicial = lerLista(P, conexao.config);
  const [lista, setLista] = useState<Servico[]>(inicial);
  const [cod, setCod] = useState("");
  const [nome, setNome] = useState("");
  const [salvando, setSalvando] = useState(false);
  const tem = (c: string) => lista.some((s) => s.codigo === c);
  const extras = lista.filter((s) => !P.opcoes.some((p) => p.codigo === s.codigo));
  const alterado = JSON.stringify(lista) !== JSON.stringify(inicial);
  const codOk = P.codigo.test(cod) && !tem(cod);

  function marcar(p: Servico, on: boolean) {
    setLista(on ? [...P.opcoes.filter((x) => x.codigo === p.codigo || tem(x.codigo)), ...extras] : lista.filter((s) => s.codigo !== p.codigo));
  }
  async function salvar() {
    setSalvando(true);
    try {
      await api.call(api.client.PUT("/integracoes/conexoes/{id}/config", { params: { path: { id: conexao.id } }, body: { config: { [P.chave]: lista } } }));
      toast(P.salvo);
      await qc.invalidateQueries({ queryKey: ["integracoes"] });
    } catch (e) {
      toast(msgErro(e, "Não foi possível salvar."), "erro");
    } finally {
      setSalvando(false);
    }
  }
  return (
    <div className="int-form" data-testid={`${P.prefixo}-servicos`}>
      <h5>{P.titulo}</h5>
      <div className="int-checks">
        {P.opcoes.map((p) => (
          <label key={p.codigo} className="ck">
            <input type="checkbox" checked={tem(p.codigo)} disabled={!pode} onChange={(e) => marcar(p, e.target.checked)} /> {p.nome} <small className="muted">· {p.codigo}</small>
          </label>
        ))}
        {extras.map((s) => (
          <div key={s.codigo} className="int-extra">
            <span><b>{s.nome || `${P.item} ${s.codigo}`}</b> <small className="muted">· {s.codigo}</small></span>
            {pode && <button type="button" className="btn sm" onClick={() => setLista(lista.filter((x) => x.codigo !== s.codigo))} aria-label={`Remover ${s.nome || s.codigo}`}>Remover</button>}
          </div>
        ))}
      </div>
      {pode && (
        <div className="fgrid g2">
          <Field label={P.rotuloCodigo} hint={P.dicaCodigo}>
            <Input inputMode="numeric" maxLength={P.tamanho} value={cod} onChange={(e) => setCod(digits(e.target.value))} aria-label={P.rotuloCodigo} data-testid={`${P.prefixo}-cod`} />
          </Field>
          <Field label="Nome de exibição" hint="Opcional.">
            <Input maxLength={40} value={nome} onChange={(e) => setNome(e.target.value)} aria-label="Nome do serviço" data-testid={`${P.prefixo}-nome`} />
          </Field>
        </div>
      )}
      {pode && (
        <div className="int-acts">
          <button type="button" className="btn" disabled={!codOk} onClick={() => { setLista([...lista, { codigo: cod, nome: nome.trim() }]); setCod(""); setNome(""); }} data-testid={`${P.prefixo}-add`}>Adicionar serviço</button>
          <Button className="primary" carregando={salvando} disabled={!alterado || lista.length === 0} onClick={() => void salvar()} data-testid={`${P.prefixo}-salvar`}>Salvar serviços</Button>
        </div>
      )}
      <p className="int-hint">{P.dicaFinal}</p>
    </div>
  );
}
