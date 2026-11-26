UPDATE matrix_templates
SET pattern = translate(
        upper(translate(
            regexp_replace(regexp_replace(raw, '\[[^]]*\]', '', 'g'), '[^[:alnum:]]', '', 'g'),
            'l', '1')),
        'OISBZG', '015826')
WHERE raw LIKE '%[%';
