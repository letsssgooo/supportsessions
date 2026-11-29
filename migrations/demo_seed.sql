INSERT INTO users (id, name, role, department) VALUES
    ('user_1', 'Анна', 'employee', 'Бухгалтерия'),
    ('user_2', 'Дмитрий', 'employee', 'Маркетинг'),
    ('eng_1', 'Алексей', 'engineer', 'ИТ-поддержка')
ON CONFLICT (id) DO NOTHING;

INSERT INTO tickets (id, owner_id, subject, description, proposed_start, proposed_end, created_at) VALUES
    (101, 'user_1', 'Не открывается отчет', 'Программа зависает при открытии месячного отчета.',
     now() + interval '1 hour', now() + interval '90 minutes', now() - interval '2 hours'),
    (102, 'user_1', 'Проблема с рабочей почтой', 'Письма остаются в папке исходящих и не отправляются.',
     now() + interval '2 hours', now() + interval '150 minutes', now() - interval '1 hour'),
    (103, 'user_2', 'Не работает камера', 'В приложении для встреч не удается включить камеру.',
     now() + interval '3 hours', now() + interval '210 minutes', now() - interval '30 minutes')
ON CONFLICT (id) DO NOTHING;
