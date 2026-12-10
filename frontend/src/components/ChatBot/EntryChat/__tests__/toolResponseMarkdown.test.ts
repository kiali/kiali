import {
  CONTENT_PREVIEW_CHARS,
  buildToolResponseMarkdown,
  isToolResponseContentTruncated,
  toMarkdownCodeBlock
} from '../toolResponseMarkdown';

describe('toolResponseMarkdown', () => {
  it('pretty-prints JSON into a fenced markdown block', () => {
    const { markdown, wasTruncated } = toMarkdownCodeBlock('{"a":1}', false);
    expect(wasTruncated).toBe(false);
    expect(markdown).toContain('```json');
    expect(markdown).toContain('"a": 1');
  });

  it('marks oversized payloads as truncated when requested', () => {
    const big = JSON.stringify({ items: Array.from({ length: 100 }, (_, i) => ({ i, name: `n-${i}` })) });
    const { markdown, wasTruncated } = toMarkdownCodeBlock(big, true);
    expect(wasTruncated).toBe(true);
    expect(markdown).toContain('…');
    expect(formatLength(big)).toBeGreaterThan(CONTENT_PREVIEW_CHARS);
  });

  it('detects truncated tool response content', () => {
    const big = JSON.stringify({ items: Array.from({ length: 100 }, (_, i) => ({ i, name: `n-${i}` })) });
    expect(
      isToolResponseContentTruncated({
        args: {},
        content: big,
        name: 'get_pods',
        status: 'success'
      })
    ).toBe(true);
    expect(
      isToolResponseContentTruncated({
        args: {},
        content: '{"ok":true}',
        name: 'get_pods',
        status: 'success'
      })
    ).toBe(false);
  });

  it('keeps parameters untruncated while truncating only the response section', () => {
    const big = JSON.stringify({ items: Array.from({ length: 100 }, (_, i) => ({ i, name: `n-${i}` })) });
    const markdown = buildToolResponseMarkdown(
      {
        args: { namespace: 'bookinfo' },
        content: big,
        name: 'get_pods',
        status: 'success'
      },
      true
    );
    expect(markdown).toContain('"namespace": "bookinfo"');
    expect(markdown).toContain('…');
  });
});

const formatLength = (content: string): number => JSON.stringify(JSON.parse(content), null, 2).length;
