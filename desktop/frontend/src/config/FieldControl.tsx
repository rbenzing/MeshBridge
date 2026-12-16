import React, { useEffect, useState } from 'react';
import type { MtField } from '../bridge/types';
import type { FieldEntry } from './catalog/types';
import type { ControlLink } from '../ui/Field';
import { Switch } from '../ui/Switch';
import { Select } from '../ui/Select';
import { NumberField } from '../ui/NumberField';
import { TextField } from '../ui/TextField';
import { Checkbox } from '../ui/Checkbox';
import { intRanges } from './validate';
import { hasBit, listText, parseList, parseNumber, sameNumber, withBit } from './rows';

export type FieldControlProps = {
  field: MtField;
  entry: FieldEntry;
  value: unknown;
  onChange: (value: unknown) => void;
  link: ControlLink;
  /** Set while a dependency switches the row off. */
  disabledReason?: string;
};

const baseType = (f: MtField) => f.type.replace(/^optional /, '');
const isNumber = (f: MtField) => {
  const t = baseType(f);
  return !!intRanges[t] || t === 'float' || t === 'double';
};

/**
 * The editor for one setting, chosen from the backend's field metadata: a switch for booleans, a select for enums
 * (only the options the backend allows), a number field with the backend's bounds, a bit-flag group, a list of
 * numbers, or text. Values are the typed values the backend uses; partial input stays visible until validation.
 */
export function FieldControl({ field, entry, value, onChange, link, disabledReason }: FieldControlProps) {
  const t = baseType(field);
  if (field.options) {
    const current = String(value ?? '');
    const options = field.options
      .filter((o) => (o.allowed && !o.deprecated) || o.name === current)
      .map((o) => ({ value: o.name, label: entry.optionLabels?.[o.name] ?? o.name }));
    return (
      <Select
        id={link.id}
        value={current}
        options={options}
        onChange={onChange}
        describedBy={link.describedBy}
        invalid={link.invalid}
        disabledReason={disabledReason}
      />
    );
  }
  if (t === 'bool')
    return (
      <Switch
        id={link.id}
        checked={value === true}
        onChange={onChange}
        describedBy={link.describedBy}
        disabledReason={disabledReason}
      />
    );
  if (entry.editor === 'bitflags' && entry.flags)
    return <FlagGroup entry={entry} value={value} onChange={onChange} link={link} disabledReason={disabledReason} />;
  if (field.type.startsWith('repeated '))
    return <ListControl value={value} onChange={onChange} link={link} disabledReason={disabledReason} />;
  if (isNumber(field))
    return (
      <NumberControl
        field={field}
        entry={entry}
        value={value}
        onChange={onChange}
        link={link}
        disabledReason={disabledReason}
      />
    );
  return (
    <TextField
      id={link.id}
      value={String(value ?? '')}
      onChange={onChange}
      describedBy={link.describedBy}
      invalid={link.invalid}
      maxBytes={field.maxBytes}
      disabledReason={disabledReason}
    />
  );
}

/** Keeps what the user typed ("-", "1.") while the typed value is NaN or incomplete; follows outside changes such as Discard. */
function NumberControl({
  field,
  entry,
  value,
  onChange,
  link,
  disabledReason,
}: Omit<FieldControlProps, 'entry' | 'field'> & { field: MtField; entry: FieldEntry }) {
  const shown = typeof value === 'number' && !Number.isNaN(value) ? String(value) : '';
  const [text, setText] = useState(shown);
  useEffect(() => {
    if (!sameNumber(parseNumber(text), value)) setText(shown);
  }, [value]); // only when the value changes, not on typing
  const integer = baseType(field) !== 'float' && baseType(field) !== 'double';
  const range = intRanges[baseType(field)];
  return (
    <NumberField
      id={link.id}
      value={text}
      integer={integer}
      unit={entry.unit}
      min={field.min ?? range?.[0]}
      max={field.max ?? range?.[1]}
      onChange={(v) => {
        setText(v);
        onChange(parseNumber(v));
      }}
      describedBy={link.describedBy}
      invalid={link.invalid}
      disabledReason={disabledReason}
    />
  );
}

function ListControl({
  value,
  onChange,
  link,
  disabledReason,
}: Pick<FieldControlProps, 'value' | 'onChange' | 'link' | 'disabledReason'>) {
  const shown = listText(value);
  const [text, setText] = useState(shown);
  useEffect(() => {
    if (listText(parseList(text)) !== shown) setText(shown);
  }, [shown]); // only when the value changes, not on typing
  return (
    <TextField
      id={link.id}
      value={text}
      placeholder="Numbers separated by commas"
      describedBy={link.describedBy}
      invalid={link.invalid}
      disabledReason={disabledReason}
      onChange={(v) => {
        setText(v);
        onChange(parseList(v));
      }}
    />
  );
}

function FlagGroup({
  entry,
  value,
  onChange,
  link,
  disabledReason,
}: Pick<FieldControlProps, 'entry' | 'value' | 'onChange' | 'link' | 'disabledReason'>) {
  return (
    <div id={link.id} role="group" aria-describedby={link.describedBy} className="cfg-flags">
      {entry.flags!.map((f) => (
        <Checkbox
          key={f.bit}
          label={f.label}
          checked={hasBit(value, f.bit)}
          onChange={(on) => onChange(withBit(value, f.bit, on))}
          disabledReason={disabledReason}
        />
      ))}
    </div>
  );
}
