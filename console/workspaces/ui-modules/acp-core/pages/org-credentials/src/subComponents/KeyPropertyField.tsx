/**
 * Copyright (c) 2026, WSO2 LLC. (https://www.wso2.com).
 *
 * WSO2 LLC. licenses this file to you under the Apache License,
 * Version 2.0 (the "License"); you may not use this file except
 * in compliance with the License.
 * You may obtain a copy of the License at
 *
 * http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

import {
  Autocomplete,
  Chip,
  FormControl,
  FormControlLabel,
  FormHelperText,
  FormLabel,
  MenuItem,
  Switch,
  TextField,
} from "@wso2/oxygen-ui";
import { TextInput } from "@agent-management-platform/views";
import type { TokenIdpKeyProperty } from "@agent-management-platform/types";
import type { KeyPropertyValue } from "../form/keyProperties";

interface KeyPropertyFieldProps {
  property: TokenIdpKeyProperty;
  value: KeyPropertyValue;
  required: boolean;
  error?: string;
  disabled?: boolean;
  onChange: (value: KeyPropertyValue) => void;
}

/** The value of an optional select's "token IdP's default" choice; sent as no value. */
const DEFAULT_CHOICE = "__default__";

/** Example values for the property types whose shape an example shows. */
const PLACEHOLDERS: Partial<Record<TokenIdpKeyProperty["type"], string>> = {
  uri: "e.g. https://app.example.com",
  number: "e.g. 3600",
};

/** One property of the OAuth2 key form, drawn from its declared type. */
export function KeyPropertyField({
  property: p,
  value,
  required,
  error,
  disabled,
  onChange,
}: KeyPropertyFieldProps) {
  const id = `oauth2-key-${p.name}`;
  const label = required ? p.label : `${p.label} (optional)`;
  const helperText = error ?? p.description;

  if (p.type === "boolean") {
    return (
      <FormControl>
        <FormControlLabel
          control={
            <Switch
              id={id}
              checked={value === true}
              disabled={disabled}
              onChange={(_, v) => onChange(v)}
            />
          }
          label={p.label}
        />
        {helperText && <FormHelperText error={!!error}>{helperText}</FormHelperText>}
      </FormControl>
    );
  }

  if (p.type === "string_list" || p.type === "multiselect") {
    const options = p.options ?? [];
    const labelOf = (v: string) => options.find((o) => o.value === v)?.label ?? v;
    return (
      <FormControl fullWidth>
        <FormLabel htmlFor={id}>{label}</FormLabel>
        <Autocomplete
          id={id}
          multiple
          freeSolo={p.type === "string_list"}
          options={options.map((o) => o.value)}
          getOptionLabel={labelOf}
          value={Array.isArray(value) ? value : []}
          disabled={disabled}
          onChange={(_, next) => onChange(next as string[])}
          renderValue={(items, getItemProps) =>
            items.map((item, index) => {
              const { key, ...itemProps } = getItemProps({ index });
              return <Chip key={key} label={labelOf(item)} size="small" {...itemProps} />;
            })
          }
          renderInput={(params) => (
            <TextField
              {...params}
              size="small"
              error={!!error}
              helperText={
                helperText ??
                (p.type === "string_list" ? "Press Enter to add each value." : undefined)
              }
            />
          )}
        />
      </FormControl>
    );
  }

  const text = typeof value === "string" ? value : "";
  // An optional select's empty choice is a sentinel: MUI renders an empty-string value as no
  // selection at all, hiding the choice's label.
  const selectValue = p.type === "select" && text === "" ? DEFAULT_CHOICE : text;
  return (
    <TextInput
      id={id}
      label={label}
      size="small"
      select={p.type === "select"}
      type={p.type === "number" ? "number" : "text"}
      placeholder={PLACEHOLDERS[p.type]}
      value={selectValue}
      onChange={(e) => onChange(e.target.value === DEFAULT_CHOICE ? "" : e.target.value)}
      error={!!error}
      helperText={helperText}
      disabled={disabled}
    >
      {p.type === "select" && !required && (
        <MenuItem value={DEFAULT_CHOICE}>The token IdP&apos;s default</MenuItem>
      )}
      {p.type === "select" &&
        (p.options ?? []).map((o) => (
          <MenuItem key={o.value} value={o.value}>
            {o.label}
          </MenuItem>
        ))}
    </TextInput>
  );
}
