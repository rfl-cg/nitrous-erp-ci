import { msgErroLocal } from "../../lib/erro";
import type { Schemas } from "@nitrous/api-client";
import { useState } from "react";
import { api } from "../../lib/session";
import "./consulta-cadastro-sefaz.css";

type Sugestao = Schemas["SugestaoCadastroFiscal"];

const indicadores = {
  1: "Contribuinte ICMS",
  2: "Contribuinte isento",
  9: "Não contribuinte",
};

export function ConsultaCadastroSEFAZ({ uf, cnpj, ie, aplicar }: {
  uf: string;
  cnpj: string;
  ie: string;
  aplicar: (sugestao: Sugestao) => void;
}) {
  const [consultando, setConsultando] = useState(false);
  const [erro, setErro] = useState("");
  const [resultado, setResultado] = useState<Schemas["ConsultaCadastroFiscal"]>();

  async function consultar() {
    setErro("");
    setResultado(undefined);
    if (!uf || (!cnpj && !ie)) {
      setErro("Informe o CNPJ ou a inscrição estadual e a UF do endereço principal.");
      return;
    }
    setConsultando(true);
    try {
      setResultado(await api.call(api.client.POST("/clientes/consulta-cadastro-sefaz", { body: { uf, cnpj, ie } })));
    } catch (e) {
      setErro(msgErroLocal(e, "Não foi possível consultar a SEFAZ."));
    } finally {
      setConsultando(false);
    }
  }

  return (
    <div className="consulta-cadastro-sefaz">
      <button className="btn" type="button" onClick={consultar} disabled={consultando}>
        {consultando ? "Consultando…" : "Consultar na SEFAZ"}
      </button>
      {erro && <small className="err" role="alert">{erro}</small>}
      {resultado && (
        <div aria-label="Resultado da consulta SEFAZ" role="region">
          <p role="status">{resultado.simulado ? "Consulta simulada" : `Situação cadastral na SEFAZ (${uf})`}</p>
          {resultado.sugestoes.map((s, index) => (
            <div className="consulta-cadastro-sefaz-item" key={index}>
              <span>{s.ie && `IE ${s.ie} · `}{s.situacao}</span>
              {s.indicador_ie && (
                <>
                  <small>{indicadores[s.indicador_ie]}</small>
                  <button className="btn" type="button" onClick={() => { setResultado(undefined); aplicar(s); }}>
                    Aplicar sugestão
                  </button>
                </>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
