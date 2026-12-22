-- 0001 identity: actors, eval cohorts, restaurants, customers, riders and
-- physical capacity slots. Design §5 table list; ROADMAP P0-06/P0-07.

CREATE TABLE eval_cohorts (
    id               uuid PRIMARY KEY,
    near_lat         double precision NOT NULL CHECK (near_lat BETWEEN -85.05112878 AND 85.05112878),
    near_lng         double precision NOT NULL CHECK (near_lng BETWEEN -180 AND 180),
    rider_count      integer NOT NULL CHECK (rider_count >= 0),
    restaurant_count integer NOT NULL CHECK (restaurant_count >= 0),
    customer_count   integer NOT NULL CHECK (customer_count >= 0),
    rider_capacity   integer NULL CHECK (rider_capacity BETWEEN 1 AND 10),
    -- SEEDING until Redis presence is initialised; only READY cohorts are
    -- reported to callers and eligible for dispatch.
    status           text NOT NULL DEFAULT 'SEEDING' CHECK (status IN ('SEEDING','READY','FAILED')),
    created_at       timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE actors (
    id            uuid PRIMARY KEY,
    role          text NOT NULL CHECK (role IN ('customer','restaurant','rider','admin')),
    username      text NULL UNIQUE CHECK (username IS NULL OR length(username) BETWEEN 3 AND 64),
    password_hash text NULL,
    enabled       boolean NOT NULL DEFAULT true,
    token_version integer NOT NULL DEFAULT 1 CHECK (token_version > 0),
    cohort_id     uuid NULL REFERENCES eval_cohorts(id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (id, role),
    CONSTRAINT actors_login_pair CHECK ((username IS NULL) = (password_hash IS NULL)),
    -- Admins are provisioned out of band, never through an eval cohort.
    CONSTRAINT actors_admin_not_eval CHECK (role <> 'admin' OR cohort_id IS NULL)
);
CREATE INDEX ix_actors_cohort ON actors(cohort_id) WHERE cohort_id IS NOT NULL;

-- Role-specific tables use a composite FK so a row can only reference an actor
-- with the matching role.
CREATE TABLE restaurants (
    actor_id   uuid PRIMARY KEY,
    role       text NOT NULL DEFAULT 'restaurant' CHECK (role = 'restaurant'),
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    pickup_lat double precision NOT NULL CHECK (pickup_lat BETWEEN -85.05112878 AND 85.05112878),
    pickup_lng double precision NOT NULL CHECK (pickup_lng BETWEEN -180 AND 180),
    FOREIGN KEY (actor_id, role) REFERENCES actors(id, role) ON DELETE CASCADE
);

CREATE TABLE customers (
    actor_id            uuid PRIMARY KEY,
    role                text NOT NULL DEFAULT 'customer' CHECK (role = 'customer'),
    default_dropoff_lat double precision NULL CHECK (default_dropoff_lat BETWEEN -85.05112878 AND 85.05112878),
    default_dropoff_lng double precision NULL CHECK (default_dropoff_lng BETWEEN -180 AND 180),
    CHECK ((default_dropoff_lat IS NULL) = (default_dropoff_lng IS NULL)),
    FOREIGN KEY (actor_id, role) REFERENCES actors(id, role) ON DELETE CASCADE
);

CREATE TABLE riders (
    actor_id        uuid PRIMARY KEY,
    role            text NOT NULL DEFAULT 'rider' CHECK (role = 'rider'),
    capacity        integer NOT NULL CHECK (capacity BETWEEN 1 AND 10),
    service_enabled boolean NOT NULL DEFAULT true,
    session_epoch   bigint NOT NULL DEFAULT 0 CHECK (session_epoch >= 0),
    route_version   bigint NOT NULL DEFAULT 0 CHECK (route_version >= 0),
    seed_lat        double precision NULL CHECK (seed_lat BETWEEN -85.05112878 AND 85.05112878),
    seed_lng        double precision NULL CHECK (seed_lng BETWEEN -180 AND 180),
    FOREIGN KEY (actor_id, role) REFERENCES actors(id, role) ON DELETE CASCADE
);

-- One row per unit of capacity. There is deliberately no assigned_count.
CREATE TABLE rider_slots (
    rider_id uuid NOT NULL REFERENCES riders(actor_id) ON DELETE CASCADE,
    slot_no  integer NOT NULL CHECK (slot_no >= 1),
    PRIMARY KEY (rider_id, slot_no)
);

-- Capacity is immutable once a rider exists (design §5: immutable during demo).
CREATE FUNCTION riders_capacity_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.capacity <> OLD.capacity THEN
        RAISE EXCEPTION 'rider capacity is immutable' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER trg_riders_capacity_immutable BEFORE UPDATE OF capacity ON riders
    FOR EACH ROW EXECUTE FUNCTION riders_capacity_immutable();

-- At commit, every touched rider must own exactly slots 1..capacity.
CREATE FUNCTION rider_slots_exact() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    rid uuid;
    cap integer;
    n integer;
    mx integer;
BEGIN
    IF TG_TABLE_NAME = 'riders' THEN
        rid := NEW.actor_id;
    ELSIF TG_OP = 'DELETE' THEN
        rid := OLD.rider_id;
    ELSE
        rid := NEW.rider_id;
    END IF;
    SELECT capacity INTO cap FROM riders WHERE actor_id = rid;
    IF cap IS NULL THEN
        RETURN NULL; -- rider deleted (cascade); nothing to check
    END IF;
    SELECT count(*), coalesce(max(slot_no), 0) INTO n, mx FROM rider_slots WHERE rider_id = rid;
    IF n <> cap OR mx <> cap THEN
        RAISE EXCEPTION 'rider % must have exactly % slots numbered 1..%, has % (max %)', rid, cap, cap, n, mx
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER trg_rider_slots_exact_riders AFTER INSERT ON riders
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION rider_slots_exact();
CREATE CONSTRAINT TRIGGER trg_rider_slots_exact_slots AFTER INSERT OR UPDATE OR DELETE ON rider_slots
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION rider_slots_exact();
