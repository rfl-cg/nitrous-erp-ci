import { useState } from "react";
import { decimalApi } from "@nitrous/numeros";
import { post } from "../api";
import { brl, num } from "../format";
import { Campo, ModalForm, Texto } from "./planos-form";
import type { Plano } from "./planos.tipos";

// SAAS-08: o efeito de um preço novo na receita mensal. Só calcula: nada é gravado nem cobrado.

type Simulacao = {
  plano_nome: string; assinaturas: number; receita_atual?: string; receita_com_preco_novo?: string;
  sem_assinatura: number; potencial_atual?: string; potencial_novo?: string;
};

const valor = (v?: string) => (v ? brl(Number(v)) : "—");

export function SimularPreco({ planos, fechar }: { planos: Plano[]; fechar: () => void }) {
  const [plano, setPlano] = useState("");
  const [mensal, setMensal] = useState("");
  const [anual, setAnual] = useState("");
  const [r, setR] = useState<Simulacao>();
  return (
    <ModalForm id="pl-simular" titulo="Simular alteração de preço" botao="Simular" fechar={fechar} semMotivo falha="Não foi possível simular."
      texto="Informe o preço novo. Quem já assinou mantém o preço contratado." aviso="A simulação não altera preços nem cobranças."
      enviar={async () => {
        setR(undefined);
        setR(await post<Simulacao>("/plataforma/planos/simular", { plano, preco_mensal: mensal ? decimalApi(mensal) : "", preco_anual: anual ? decimalApi(anual) : "" }));
      }}>
      {(e) => (
        <>
          <Campo nome="plano" rotulo="Plano" erros={e} inteiro>
            {(p) => (
              <select className="sel" value={plano} onChange={(ev) => { setPlano(ev.target.value); setR(undefined); }} {...p}>
                <option value="">Selecione o plano</option>
                {planos.map((x) => <option key={x.codigo} value={x.codigo}>{x.nome}</option>)}
              </select>
            )}
          </Campo>
          <Texto nome="preco_mensal" rotulo="Preço mensal novo (R$)" erros={e} valor={mensal} mudar={(v) => { setMensal(v); setR(undefined); }} inputMode="decimal" inteiro />
          <Texto nome="preco_anual" rotulo="Preço anual novo (R$)" erros={e} valor={anual} mudar={(v) => { setAnual(v); setR(undefined); }} inputMode="decimal" inteiro />
          {r ? (
            <div className="pl-cheio" role="status">
              <dl className="kv">
                <dt>Assinaturas ativas do plano</dt><dd>{num(r.assinaturas)}</dd>
                <dt>Receita mensal contratada</dt><dd>{valor(r.receita_atual)}</dd>
                <dt>Com o preço novo aplicado a elas</dt><dd>{valor(r.receita_com_preco_novo)}</dd>
                <dt>Empresas do plano sem assinatura</dt><dd>{num(r.sem_assinatura)}</dd>
                <dt>Potencial mensal com o preço atual</dt><dd>{valor(r.potencial_atual)}</dd>
                <dt>Potencial mensal com o preço novo</dt><dd>{valor(r.potencial_novo)}</dd>
              </dl>
            </div>
          ) : null}
        </>
      )}
    </ModalForm>
  );
}
