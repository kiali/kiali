import type { Tool } from 'types/Chatbot';
import { t } from 'utils/I18nUtils';

export const CONTENT_PREVIEW_CHARS = 1200;

export type FormatToolPayloadResult = {
  language: string;
  text: string;
};

/** Pretty-print JSON when possible; otherwise return plain text. */
export const formatToolPayload = (value: unknown): FormatToolPayloadResult => {
  try {
    if (typeof value === 'string') {
      const trimmed = value.trim();
      if (!trimmed) {
        return { language: '', text: value };
      }
      return { language: 'json', text: JSON.stringify(JSON.parse(trimmed), null, 2) };
    }
    return { language: 'json', text: JSON.stringify(value, null, 2) };
  } catch {
    return { language: '', text: typeof value === 'string' ? value : String(value) };
  }
};

export const toMarkdownCodeBlock = (value: unknown, truncate = false): { markdown: string; wasTruncated: boolean } => {
  const { language, text } = formatToolPayload(value);
  const wasTruncated = truncate && text.length > CONTENT_PREVIEW_CHARS;
  const preview = wasTruncated ? `${text.slice(0, CONTENT_PREVIEW_CHARS)}\n…` : text;
  const markdown = language ? `\`\`\`${language}\n${preview}\n\`\`\`` : `\`\`\`\n${preview}\n\`\`\``;
  return { markdown, wasTruncated };
};

export const isToolResponseContentTruncated = (tool: Tool): boolean => {
  if (tool.content?.trim()) {
    return formatToolPayload(tool.content).text.length > CONTENT_PREVIEW_CHARS;
  }
  if (tool.structuredContent) {
    return formatToolPayload(tool.structuredContent).text.length > CONTENT_PREVIEW_CHARS;
  }
  return false;
};

export const toolStatusSubheading = (tool: Tool): string => {
  if (tool.isDenied) {
    return `> ${t('Rejected')}`;
  }
  if (tool.status === 'error') {
    return `> ${t('Failed')}`;
  }
  if (tool.status === 'truncated') {
    return `> ${t('Truncated')}`;
  }
  if (tool.serverName) {
    return `> ${t('Completed')} · ${tool.serverName}`;
  }
  return `> ${t('Completed')}`;
};

export const buildToolResponseMarkdown = (tool: Tool, truncateResponse = false): string => {
  const parts: string[] = [];

  if (tool.isDenied) {
    parts.push(t('This tool call was rejected.'));
    if (tool.args && Object.keys(tool.args).length > 0) {
      parts.push(`**${t('Parameters')}**`);
      parts.push(toMarkdownCodeBlock(tool.args, false).markdown);
    }
    return parts.join('\n\n');
  }

  if (tool.description?.trim()) {
    parts.push(tool.description.trim());
  }

  if (tool.args && Object.keys(tool.args).length > 0) {
    parts.push(`**${t('Parameters')}**`);
    parts.push(toMarkdownCodeBlock(tool.args, false).markdown);
  }

  if (tool.content?.trim()) {
    parts.push(`**${t('Response')}**`);
    parts.push(toMarkdownCodeBlock(tool.content, truncateResponse).markdown);
  } else if (tool.structuredContent) {
    parts.push(`**${t('Response')}**`);
    parts.push(toMarkdownCodeBlock(tool.structuredContent, truncateResponse).markdown);
  }

  if (tool.uiResourceUri) {
    parts.push(`**${t('UI resource')}:** \`${tool.uiResourceUri}\``);
  }

  return parts.join('\n\n');
};
