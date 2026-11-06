-- +goose Up
-- netacad_goals из 00001 так и не использовался: он про «темы» и хранит per_day/done_topics,
-- а трекер считает модули и долг вычисляет. Заменяем новыми таблицами.
DROP TABLE netacad_goals;

-- Единственная активная цель. Даты — календарные дни по Алматы.
CREATE TABLE net_goal (
    id            SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    total_modules INT  NOT NULL CHECK (total_modules >= 1),
    start_date    DATE NOT NULL, -- день первой /netgoal; при обновлении цели не меняется
    end_date      DATE NOT NULL, -- последний день плана, включительно
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (end_date > start_date)
);

-- Статус модуля по номеру. Нет строки — модуль не начат.
CREATE TABLE net_modules (
    num        INT PRIMARY KEY CHECK (num >= 1),
    status     TEXT NOT NULL,  -- skimmed, read, closed (только из констант domain.Module*)
    done_at    TIMESTAMPTZ,    -- когда модуль впервые стал read/closed; NULL у skimmed
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE net_labs (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    done_at    TIMESTAMPTZ
);

-- Отправленные (или взятые в работу) ежедневные сводки: одна строка на локальную дату и слот.
CREATE TABLE net_checkins (
    local_date DATE NOT NULL,
    slot       TEXT NOT NULL,  -- noon, evening (только из констант domain.Checkin*)
    claimed_at TIMESTAMPTZ NOT NULL,
    sent_at    TIMESTAMPTZ,
    PRIMARY KEY (local_date, slot)
);

-- +goose Down
DROP TABLE net_checkins;
DROP TABLE net_labs;
DROP TABLE net_modules;
DROP TABLE net_goal;

CREATE TABLE netacad_goals (
    id           BIGSERIAL PRIMARY KEY,
    total_topics INT NOT NULL,
    per_day      INT NOT NULL,
    done_topics  INT NOT NULL DEFAULT 0,
    start_date   DATE NOT NULL,
    end_date     DATE NOT NULL,
    active       BOOLEAN NOT NULL DEFAULT true
);
