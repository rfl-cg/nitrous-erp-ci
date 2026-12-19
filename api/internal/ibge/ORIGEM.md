# Municípios do IBGE (código, UF, nome)

Dado público do IBGE (Divisão Territorial Brasileira), sem restrição de uso. Origem:
<https://servicodados.ibge.gov.br/api/v1/localidades/municipios?view=nivelado> (API de Localidades do IBGE).

- Baixado em **29/11/2026**.
- Arquivo gerado: `municipios.tsv` (código IBGE de 7 dígitos, UF, nome; ordenado pelo código; 5.571 linhas, ou seja, os 5.570 municípios
  mais o distrito estadual de Fernando de Noronha/PE, que o IBGE lista como município).
- `sha256` de `municipios.tsv`: `cf60b26d751d3c7240675f98a957e0e5eed2e7434b4e65eabd690eb4373de440`.
- Conversão: `municipio-id`, `UF-sigla` e `municipio-nome` do JSON `nivelado`, um por linha, separados por tabulação. Nada foi editado.

A migration `0245_municipios_ibge.sql` repete os mesmos dados numa tabela global (para o preenchimento em lote em SQL). Para atualizar:
baixe de novo, regere o `municipios.tsv`, rode `python3 -I scripts/ibge-gerar-migration.py` e crie uma migration nova (nunca edite a 0245).
O teste `TestMunicipiosIBGETabelaIgualEmbutida` confere que a tabela e o arquivo embutido são iguais.
