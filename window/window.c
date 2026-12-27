// The native window of Kojelauta.
//
// The program starts this one and talks to it over stdin and stdout, one line per message, fields separated by tabs and
// escaped like C strings. The window keeps no state of its own: it shows what the program reports and sends back clicks.
#define G_DISABLE_DEPRECATION_WARNINGS
#include <gio/gunixinputstream.h>
#include <gtk/gtk.h>
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#define APP "Kojelauta"
#define LAUNCH_OPTION "WINEDLLOVERRIDES=\"winhttp=n,b\" %command%"

static GMainLoop *loop;
static GtkWidget *window, *page, *header, *version_label, *stack, *cluster, *status_row, *status_dot, *status_title, *status_detail, *demo_summer,
    *demo_winter, *demo_stop, *lists, *wear_list, *other_heading, *other_list, *need_list, *fact_list, *car_label, *game_list, *search_button,
    *games_note, *qr_picture, *qr_missing, *phones_label, *link_button, *firewall_label, *report_note, *log_view;
static GtkTextBuffer *log_buffer;
static GPtrArray *block; // the lines of the state that is being received
static char *phone_link, *last_qr;
static gboolean full; // only the gauges, on the whole screen

static void send_line(const char *command, const char *argument) {
  if (argument != NULL) {
    char *escaped = g_strescape(argument, NULL);
    printf("%s\t%s\n", command, escaped);
    g_free(escaped);
  } else {
    printf("%s\n", command);
  }
  fflush(stdout);
}

static const char *field(char **line, guint n) { return n < g_strv_length(line) ? line[n] : ""; }
static gboolean flag(char **line, guint n) { return strcmp(field(line, n), "1") == 0; }

// ---- the gauges ----

enum { SPEED, RPM, FUEL, TEMP, DIALS };

#define RGB(h) {((h) >> 16 & 255) / 255.0, ((h) >> 8 & 255) / 255.0, ((h)&255) / 255.0}
typedef struct {
  double ground[3], face[3], edge[3], mark[3], dim[3], needle[3], alarm[3];
} Palette;

// Warm paint for My Summer Car, a green backlight for My Winter Car.
static const Palette palettes[] = {
    {RGB(0x13100e), RGB(0x1c1714), RGB(0x3a312b), RGB(0xf3e9d2), RGB(0xa39682), RGB(0xff6a1f), RGB(0xff5436)},
    {RGB(0x0a1012), RGB(0x101a1c), RGB(0x27393c), RGB(0xc4f5e4), RGB(0x7fa39c), RGB(0xff4f3d), RGB(0xff5a4a)},
};

#define CLUSTER_TYPE (cluster_get_type())
G_DECLARE_FINAL_TYPE(Cluster, cluster, KOJE, CLUSTER, GtkWidget)

struct _Cluster {
  GtkWidget parent;
  int game; // index into palettes
  char *name, *gear, *clock;
  gboolean belt;                                 // the driver forgot it
  double value[DIALS], shown[DIALS], top[DIALS]; // a value is NAN while the game does not tell it
  double limit;                                  // where the engine's red range ends
  GdkTexture *face;                              // everything that does not move
  int face_width, face_height, face_scale;
  guint tick;
  gint64 last;
};
G_DEFINE_TYPE(Cluster, cluster, GTK_TYPE_WIDGET)

typedef struct {
  double x, y, r; // centre and radius
} Place;

typedef struct {
  Place dial[DIALS];
  double pad, strip;                // the strip on top holds the car's name and the clock
  double gear_y, gear_size, belt_y; // both are centred
} Layout;

static double dial_radius(double width) { return width * .168; }

static Layout lay_out(double w, double h) {
  Layout l;
  l.pad = fmax(10, w * .017);
  l.strip = fmax(22, w * .034);
  double r = fmin(dial_radius(w), (h - l.strip - 2 * l.pad) / 2), y = l.strip + l.pad / 2 + (h - l.strip - l.pad) / 2;
  double middle = w - 4 * r - 5 * l.pad, small = fmin((middle - l.pad * .6) / 4, r * .5);
  l.dial[SPEED] = (Place){1.5 * l.pad + r, y, r};
  l.dial[RPM] = (Place){w - 1.5 * l.pad - r, y, r};
  l.dial[FUEL] = (Place){w / 2 - small - l.pad * .3, y + r - small, small};
  l.dial[TEMP] = (Place){w / 2 + small + l.pad * .3, y + r - small, small};
  l.gear_size = r * .46;
  l.gear_y = y - r * .56;
  l.belt_y = l.gear_y + l.gear_size * .85;
  return l;
}

static double turn(double part) { return (-135 + 270 * part) * G_PI / 180; }

static PangoLayout *text_layout(Cluster *c, const char *text, double size, gboolean bold) {
  PangoLayout *p = gtk_widget_create_pango_layout(GTK_WIDGET(c), text);
  PangoFontDescription *font = pango_font_description_copy(pango_context_get_font_description(pango_layout_get_context(p)));
  pango_font_description_set_absolute_size(font, fmax(size, 1) * PANGO_SCALE);
  pango_font_description_set_weight(font, bold ? PANGO_WEIGHT_SEMIBOLD : PANGO_WEIGHT_NORMAL);
  pango_layout_set_font_description(p, font);
  pango_font_description_free(font);
  PangoAttrList *digits = pango_attr_list_new();
  pango_attr_list_insert(digits, pango_attr_font_features_new("tnum=1")); // all digits equally wide, so that numbers do not dance
  pango_layout_set_attributes(p, digits);
  pango_attr_list_unref(digits);
  return p;
}

// text_at finds the corner of a text whose middle, or whose left or right end, is at x and whose middle is at y.
static void text_at(PangoLayout *p, double *x, double *y, double align) {
  PangoRectangle ink, logical;
  pango_layout_get_extents(p, &ink, &logical);
  *x -= (logical.x + logical.width * align) / (double)PANGO_SCALE;
  *y -= (ink.y + ink.height / 2.0) / PANGO_SCALE;
}

static void face_text(Cluster *c, cairo_t *cr, const char *text, double x, double y, double size, const double *colour) {
  PangoLayout *p = text_layout(c, text, size, FALSE);
  text_at(p, &x, &y, .5);
  cairo_set_source_rgb(cr, colour[0], colour[1], colour[2]);
  cairo_move_to(cr, x, y);
  pango_cairo_show_layout(cr, p);
  g_object_unref(p);
}

static void face_dial(Cluster *c, cairo_t *cr, const Palette *pal, int which, Place at) {
  static const struct {
    const char *unit;
    double unit_y, unit_size, label_size;
    int minor;
  } kinds[] = {{"km/h", 32, 13, 15, 4}, {"rpm × 1000", 32, 12, 18, 4}, {"fuel", 31, 22, 0, 4}, {"engine", 31, 22, 0, 4}};
  double top = c->top[which], u = at.r / 98;
  double step = which == SPEED ? (top > 200 ? 40 : 20) : which == RPM ? 1000 : top / 2;
  cairo_new_path(cr);
  cairo_arc(cr, at.x, at.y, at.r, 0, 2 * G_PI);
  cairo_set_source_rgb(cr, pal->face[0], pal->face[1], pal->face[2]);
  cairo_fill_preserve(cr);
  cairo_set_source_rgb(cr, pal->edge[0], pal->edge[1], pal->edge[2]);
  cairo_set_line_width(cr, 1.5 * u);
  cairo_stroke(cr);
  int ticks = (int)lround(top / step) * kinds[which].minor;
  for (int i = 0; i <= ticks; i++) {
    double v = i * step / kinds[which].minor, a = turn(v / top), dx = sin(a), dy = -cos(a);
    gboolean big = i % kinds[which].minor == 0;
    gboolean red = (which == RPM && v >= c->limit - 500) || (which == FUEL && v < .2) || (which == TEMP && v >= 105);
    const double *colour = red ? pal->alarm : pal->mark;
    double inner = big ? 78 : 85;
    cairo_set_source_rgb(cr, colour[0], colour[1], colour[2]);
    cairo_set_line_width(cr, (big ? 3 : 1.4) * u);
    cairo_move_to(cr, at.x + dx * 92 * u, at.y + dy * 92 * u);
    cairo_line_to(cr, at.x + dx * inner * u, at.y + dy * inner * u);
    cairo_stroke(cr);
    if (big && kinds[which].label_size > 0) {
      char number[16];
      g_snprintf(number, sizeof number, "%d", (int)lround(which == RPM ? v / 1000 : v));
      face_text(c, cr, number, at.x + dx * 63 * u, at.y + dy * 63 * u, kinds[which].label_size * u, pal->mark);
    }
  }
  face_text(c, cr, kinds[which].unit, at.x, at.y + kinds[which].unit_y * u, kinds[which].unit_size * u, pal->dim);
}

static void rounded_box(cairo_t *cr, double x, double y, double w, double h, double r) {
  cairo_new_path(cr);
  cairo_arc(cr, x + w - r, y + r, r, -G_PI / 2, 0);
  cairo_arc(cr, x + w - r, y + h - r, r, 0, G_PI / 2);
  cairo_arc(cr, x + r, y + h - r, r, G_PI / 2, G_PI);
  cairo_arc(cr, x + r, y + r, r, G_PI, 1.5 * G_PI);
  cairo_close_path(cr);
}

static void make_face(Cluster *c, int w, int h, int scale, const Layout *l) {
  const Palette *pal = &palettes[c->game];
  cairo_surface_t *s = cairo_image_surface_create(CAIRO_FORMAT_ARGB32, w * scale, h * scale);
  cairo_t *cr = cairo_create(s);
  cairo_scale(cr, scale, scale);
  rounded_box(cr, 0, 0, w, h, full ? 0.01 : 10);
  cairo_set_source_rgb(cr, pal->ground[0], pal->ground[1], pal->ground[2]);
  cairo_fill(cr);
  for (int i = 0; i < DIALS; i++) face_dial(c, cr, pal, i, l->dial[i]);
  double size = l->gear_size;
  rounded_box(cr, w / 2.0 - size * .58, l->gear_y - size * .6, size * 1.16, size * 1.2, size * .18);
  cairo_set_source_rgb(cr, pal->face[0], pal->face[1], pal->face[2]);
  cairo_fill_preserve(cr);
  cairo_set_source_rgb(cr, pal->edge[0], pal->edge[1], pal->edge[2]);
  cairo_set_line_width(cr, fmax(1, size * .025));
  cairo_stroke(cr);
  cairo_destroy(cr);
  cairo_surface_flush(s);
  int stride = cairo_image_surface_get_stride(s);
  GBytes *bytes = g_bytes_new(cairo_image_surface_get_data(s), (gsize)stride * h * scale);
  g_clear_object(&c->face);
  c->face = gdk_memory_texture_new(w * scale, h * scale, GDK_MEMORY_DEFAULT, bytes, stride);
  c->face_width = w, c->face_height = h, c->face_scale = scale;
  g_bytes_unref(bytes);
  cairo_surface_destroy(s);
}

static void draw_text(Cluster *c, GtkSnapshot *snapshot, const char *text, double x, double y, double align, double size, gboolean bold,
                      const double *colour, double strength) {
  if (text == NULL || *text == 0) return;
  PangoLayout *p = text_layout(c, text, size, bold);
  text_at(p, &x, &y, align);
  gtk_snapshot_save(snapshot);
  gtk_snapshot_translate(snapshot, &GRAPHENE_POINT_INIT(x, y));
  gtk_snapshot_append_layout(snapshot, p, &(GdkRGBA){colour[0], colour[1], colour[2], strength});
  gtk_snapshot_restore(snapshot);
  g_object_unref(p);
}

static void draw_needle(Cluster *c, GtkSnapshot *snapshot, const Palette *pal, int which, Place at) {
  static const double shape[4][2] = {{-3, 12}, {-1.2, -80}, {1.2, -80}, {3, 12}};
  double a = turn(c->shown[which] / c->top[which]), u = at.r / 98, x[4], y[4], hub = 10 * u;
  double left = at.x - hub, right = at.x + hub, up = at.y - hub, down = at.y + hub;
  for (int i = 0; i < 4; i++) {
    x[i] = at.x + (shape[i][0] * cos(a) - shape[i][1] * sin(a)) * u;
    y[i] = at.y + (shape[i][0] * sin(a) + shape[i][1] * cos(a)) * u;
    left = fmin(left, x[i]), right = fmax(right, x[i]), up = fmin(up, y[i]), down = fmax(down, y[i]);
  }
  left = floor(left) - 1, up = floor(up) - 1;
  cairo_t *cr = gtk_snapshot_append_cairo(snapshot, &GRAPHENE_RECT_INIT(left, up, ceil(right) + 1 - left, ceil(down) + 1 - up));
  cairo_move_to(cr, x[0], y[0]);
  for (int i = 1; i < 4; i++) cairo_line_to(cr, x[i], y[i]);
  cairo_close_path(cr);
  cairo_set_source_rgba(cr, pal->needle[0], pal->needle[1], pal->needle[2], isnan(c->value[which]) ? .3 : 1);
  cairo_fill(cr);
  cairo_arc(cr, at.x, at.y, hub, 0, 2 * G_PI);
  cairo_set_source_rgb(cr, pal->edge[0], pal->edge[1], pal->edge[2]);
  cairo_fill(cr);
  cairo_destroy(cr);
}

static void value_text(Cluster *c, int which, char *text, gsize size) {
  static const char *const formats[] = {"%.0f", "%.0f", "%.0f%%", "%.0f °C"};
  double v = c->value[which];
  if (isnan(v))
    g_strlcpy(text, "–", size);
  else
    g_snprintf(text, size, formats[which], which == RPM ? round(v / 50) * 50 : which == FUEL ? v * 100 : v);
}

static void cluster_snapshot(GtkWidget *widget, GtkSnapshot *snapshot) {
  Cluster *c = KOJE_CLUSTER(widget);
  int w = gtk_widget_get_width(widget), h = gtk_widget_get_height(widget), scale = gtk_widget_get_scale_factor(widget);
  if (w < 50 || h < 50) return;
  const Palette *pal = &palettes[c->game];
  Layout l = lay_out(w, h);
  if (c->face == NULL || c->face_width != w || c->face_height != h || c->face_scale != scale) make_face(c, w, h, scale, &l);
  gtk_snapshot_append_texture(snapshot, c->face, &GRAPHENE_RECT_INIT(0, 0, w, h));
  double line = l.strip * .62, middle = l.pad * .5 + l.strip * .5;
  draw_text(c, snapshot, c->name, l.pad * 1.5, middle, 0, line, TRUE, pal->mark, 1);
  draw_text(c, snapshot, c->clock, w - l.pad * 1.5, middle, 1, line, FALSE, pal->dim, 1);
  draw_text(c, snapshot, *c->gear != 0 ? c->gear : "–", w / 2.0, l.gear_y, .5, l.gear_size * .92, TRUE, pal->mark, *c->gear != 0 ? 1 : .3);
  if (c->belt) draw_text(c, snapshot, "Seatbelt off", w / 2.0, l.belt_y, .5, line * .85, FALSE, pal->alarm, 1);
  for (int i = 0; i < DIALS; i++) {
    char text[32];
    value_text(c, i, text, sizeof text);
    Place at = l.dial[i];
    double u = at.r / 98;
    draw_text(c, snapshot, text, at.x, at.y + (i < FUEL ? 64 : 63) * u, .5, (i < FUEL ? 26 : 30) * u, TRUE, pal->mark, isnan(c->value[i]) ? .3 : 1);
  }
  for (int i = 0; i < DIALS; i++) draw_needle(c, snapshot, pal, i, l.dial[i]);
}

static gboolean cluster_tick(GtkWidget *widget, GdkFrameClock *clock, gpointer unused) {
  Cluster *c = KOJE_CLUSTER(widget);
  gint64 now = gdk_frame_clock_get_frame_time(clock);
  double passed = (now - c->last) / 1e6;
  if (passed < .012) return G_SOURCE_CONTINUE; // a fast screen does not need more
  c->last = now;
  gboolean smooth, moving = FALSE;
  g_object_get(gtk_widget_get_settings(widget), "gtk-enable-animations", &smooth, NULL);
  double part = smooth ? 1 - exp(-fmin(passed, .1) / .07) : 1;
  for (int i = 0; i < DIALS; i++) {
    double goal = isnan(c->value[i]) ? 0 : CLAMP(c->value[i], 0, c->top[i]), way = goal - c->shown[i];
    if (fabs(way) < c->top[i] * .0004) {
      c->shown[i] = goal;
    } else {
      c->shown[i] += way * part;
      moving = TRUE;
    }
  }
  gtk_widget_queue_draw(widget);
  if (moving) return G_SOURCE_CONTINUE;
  c->tick = 0;
  return G_SOURCE_REMOVE;
}

// cluster_update takes a line: live, game, car, speed, rpm, highest rpm, gear, fuel, temperature, belt, clock.
static void cluster_update(Cluster *c, char **line) {
  static const guint fields[DIALS] = {3, 4, 7, 8};
  int game = strcmp(field(line, 1), "mwc") == 0;
  gboolean redraw = game != c->game;
  c->game = game;
  if (g_strcmp0(c->name, field(line, 2)) != 0) {
    c->top[SPEED] = 200; // another car
    redraw = TRUE;
  }
  g_free(c->name), g_free(c->gear), g_free(c->clock);
  c->name = g_strdup(field(line, 2)), c->gear = g_strdup(field(line, 6)), c->clock = g_strdup(field(line, 10));
  c->belt = flag(line, 9);
  for (int i = 0; i < DIALS; i++) c->value[i] = *field(line, fields[i]) != 0 ? g_ascii_strtod(field(line, fields[i]), NULL) : NAN;
  if (c->value[SPEED] > c->top[SPEED]) c->top[SPEED] = 280, redraw = TRUE;
  double limit = g_ascii_strtod(field(line, 5), NULL);
  if (limit > 500 && limit < 20000 && limit != c->limit) {
    c->limit = limit;
    c->top[RPM] = floor(limit / 1000 + 1) * 1000;
    redraw = TRUE;
  }
  if (redraw) g_clear_object(&c->face);
  if (c->tick == 0) {
    c->last = 0;
    c->tick = gtk_widget_add_tick_callback(GTK_WIDGET(c), cluster_tick, NULL, NULL);
  }
}

static void cluster_measure(GtkWidget *widget, GtkOrientation orientation, int for_size, int *minimum, int *natural, int *a, int *b) {
  if (orientation == GTK_ORIENTATION_HORIZONTAL) {
    *minimum = 420;
    *natural = 840;
    return;
  }
  double w = for_size > 0 ? for_size : 840;
  Layout l = lay_out(w, 10000);
  *natural = (int)ceil(2 * dial_radius(w) + l.strip + 2 * l.pad);
  *minimum = full ? 200 : *natural;
}

static GtkSizeRequestMode cluster_mode(GtkWidget *widget) { return GTK_SIZE_REQUEST_HEIGHT_FOR_WIDTH; }

static void cluster_finalize(GObject *object) {
  Cluster *c = KOJE_CLUSTER(object);
  g_clear_object(&c->face);
  g_free(c->name), g_free(c->gear), g_free(c->clock);
  G_OBJECT_CLASS(cluster_parent_class)->finalize(object);
}

static void cluster_class_init(ClusterClass *class) {
  GtkWidgetClass *widget = GTK_WIDGET_CLASS(class);
  G_OBJECT_CLASS(class)->finalize = cluster_finalize;
  widget->snapshot = cluster_snapshot;
  widget->measure = cluster_measure;
  widget->get_request_mode = cluster_mode;
  gtk_widget_class_set_accessible_role(widget, GTK_ACCESSIBLE_ROLE_IMG);
}

static void cluster_init(Cluster *c) {
  c->name = g_strdup(""), c->gear = g_strdup(""), c->clock = g_strdup("");
  c->top[SPEED] = 200, c->top[RPM] = 8000, c->top[FUEL] = 1, c->top[TEMP] = 120;
  c->limit = 7500;
  for (int i = 0; i < DIALS; i++) c->value[i] = NAN;
}

static void cluster_describe(Cluster *c) {
  char v[DIALS][32];
  for (int i = 0; i < DIALS; i++) value_text(c, i, v[i], sizeof v[i]);
  char *text = *c->name == 0 ? g_strdup("Gauges. No car.")
                             : g_strdup_printf("%s: %s km/h, %s rpm, gear %s, fuel %s, engine %s", c->name, v[SPEED], v[RPM], c->gear, v[FUEL], v[TEMP]);
  gtk_accessible_update_property(GTK_ACCESSIBLE(c), GTK_ACCESSIBLE_PROPERTY_LABEL, text, -1);
  g_free(text);
}

// ---- building blocks ----

static GtkWidget *label_new(const char *text, const char *css) {
  GtkWidget *l = gtk_label_new(text);
  gtk_label_set_xalign(GTK_LABEL(l), 0);
  gtk_label_set_wrap(GTK_LABEL(l), TRUE);
  gtk_label_set_wrap_mode(GTK_LABEL(l), PANGO_WRAP_WORD_CHAR);
  gtk_label_set_natural_wrap_mode(GTK_LABEL(l), GTK_NATURAL_WRAP_NONE);
  if (css != NULL) gtk_widget_add_css_class(l, css);
  return l;
}

static GtkWidget *box_new(GtkOrientation orientation, int spacing) { return gtk_box_new(orientation, spacing); }

static void add(GtkWidget *box, GtkWidget *child) { gtk_box_append(GTK_BOX(box), child); }

static void clicked(GtkButton *button, gpointer unused) {
  send_line(g_object_get_data(G_OBJECT(button), "command"), g_object_get_data(G_OBJECT(button), "argument"));
}

static GtkWidget *button_new(const char *text, const char *command, const char *argument) {
  GtkWidget *b = gtk_button_new_with_label(text);
  gtk_widget_set_valign(b, GTK_ALIGN_CENTER);
  gtk_widget_set_halign(b, GTK_ALIGN_START);
  if (command != NULL) {
    g_object_set_data_full(G_OBJECT(b), "command", g_strdup(command), g_free);
    g_object_set_data_full(G_OBJECT(b), "argument", g_strdup(argument), g_free);
    g_signal_connect(b, "clicked", G_CALLBACK(clicked), NULL);
  }
  return b;
}

static GtkWidget *card_new(const char *title, GtkWidget **frame) {
  GtkWidget *f = gtk_frame_new(NULL), *box = box_new(GTK_ORIENTATION_VERTICAL, 10);
  gtk_widget_add_css_class(f, "section");
  gtk_frame_set_child(GTK_FRAME(f), box);
  gtk_accessible_update_property(GTK_ACCESSIBLE(f), GTK_ACCESSIBLE_PROPERTY_LABEL, title, -1);
  add(box, label_new(title, "heading"));
  *frame = f;
  return box;
}

static GtkWidget *dot_new(void) {
  GtkWidget *dot = gtk_label_new("●");
  gtk_widget_set_valign(dot, GTK_ALIGN_START);
  gtk_accessible_update_state(GTK_ACCESSIBLE(dot), GTK_ACCESSIBLE_STATE_HIDDEN, TRUE, -1);
  return dot;
}

static void set_dot(GtkWidget *dot, gboolean on) {
  gtk_widget_remove_css_class(dot, on ? "dim-label" : "success");
  gtk_widget_add_css_class(dot, on ? "success" : "dim-label");
}

static void clear_box(GtkWidget *box) {
  GtkWidget *child;
  while ((child = gtk_widget_get_first_child(box)) != NULL) gtk_box_remove(GTK_BOX(box), child);
}

static void set_note(GtkWidget *label, const char *text) {
  gtk_label_set_text(GTK_LABEL(label), text);
  gtk_widget_set_visible(label, *text != 0);
}

// ---- state from the program ----

#define EACH(kind, line)                    \
  for (guint i_ = 0; i_ < block->len; i_++) \
    for (char **line = block->pdata[i_]; line != NULL && strcmp(line[0], kind) == 0; line = NULL)

// changed tells whether some fields of the lines of one kind differ from the last time. If they do, the list is emptied, to
// be filled again; an unchanged list keeps its place and its focus.
static gboolean changed(GtkWidget *list, const char *kind, guint fields) {
  GString *all = g_string_new(NULL);
  EACH(kind, line) {
    for (guint i = 1; i <= fields; i++) g_string_append_printf(all, "%s\t", field(line, i));
    g_string_append_c(all, '\n');
  }
  const char *old = g_object_get_data(G_OBJECT(list), "shown");
  gboolean differs = old == NULL || strcmp(old, all->str) != 0;
  if (differs) {
    g_object_set_data_full(G_OBJECT(list), "shown", g_string_free(all, FALSE), g_free);
    clear_box(list);
  } else {
    g_string_free(all, TRUE);
  }
  return differs;
}

// fill_meters shows lines of a name, a value from 0 to 100, a text and whether it is bad.
static void fill_meters(GtkWidget *list, const char *kind, const char *empty) {
  gboolean any = FALSE;
  if (changed(list, kind, 1)) {
    EACH(kind, line) {
      GtkWidget *row = box_new(GTK_ORIENTATION_HORIZONTAL, 12), *name = gtk_label_new(field(line, 1)), *bar = gtk_level_bar_new_for_interval(0, 100);
      gtk_label_set_xalign(GTK_LABEL(name), 0);
      gtk_label_set_ellipsize(GTK_LABEL(name), PANGO_ELLIPSIZE_END);
      gtk_widget_set_hexpand(name, TRUE);
      gtk_level_bar_remove_offset_value(GTK_LEVEL_BAR(bar), GTK_LEVEL_BAR_OFFSET_LOW);
      gtk_level_bar_remove_offset_value(GTK_LEVEL_BAR(bar), GTK_LEVEL_BAR_OFFSET_HIGH);
      gtk_level_bar_remove_offset_value(GTK_LEVEL_BAR(bar), GTK_LEVEL_BAR_OFFSET_FULL);
      gtk_widget_set_size_request(bar, 150, -1);
      gtk_widget_set_valign(bar, GTK_ALIGN_CENTER);
      gtk_accessible_update_property(GTK_ACCESSIBLE(bar), GTK_ACCESSIBLE_PROPERTY_LABEL, field(line, 1), -1);
      GtkWidget *number = gtk_label_new("");
      gtk_label_set_width_chars(GTK_LABEL(number), 5);
      gtk_label_set_xalign(GTK_LABEL(number), 1);
      gtk_widget_add_css_class(row, "meter");
      add(row, name);
      add(row, bar);
      add(row, number);
      add(list, row);
    }
    EACH(kind, line) any = TRUE;
    if (!any && empty != NULL) add(list, label_new(empty, "dim-label"));
  }
  GtkWidget *row = gtk_widget_get_first_child(list);
  EACH(kind, line) {
    if (row == NULL) return;
    GtkWidget *number = gtk_widget_get_last_child(row), *bar = gtk_widget_get_prev_sibling(number);
    gtk_level_bar_set_value(GTK_LEVEL_BAR(bar), CLAMP(g_ascii_strtod(field(line, 2), NULL), 0, 100));
    gtk_label_set_text(GTK_LABEL(number), field(line, 3));
    if (flag(line, 4))
      gtk_widget_add_css_class(row, "bad");
    else
      gtk_widget_remove_css_class(row, "bad");
    row = gtk_widget_get_next_sibling(row);
  }
}

// fill_facts shows lines of a name and a text.
static gboolean fill_facts(GtkWidget *list, const char *kind) {
  gboolean any = FALSE;
  if (changed(list, kind, 2)) {
    EACH(kind, line) {
      GtkWidget *row = box_new(GTK_ORIENTATION_HORIZONTAL, 12), *name = gtk_label_new(field(line, 1)), *text = gtk_label_new(field(line, 2));
      gtk_label_set_xalign(GTK_LABEL(name), 0);
      gtk_label_set_ellipsize(GTK_LABEL(name), PANGO_ELLIPSIZE_END);
      gtk_widget_set_hexpand(name, TRUE);
      add(row, name);
      add(row, text);
      add(list, row);
    }
  }
  EACH(kind, line) any = TRUE;
  return any;
}

static void show_qr(char **line) {
  gtk_widget_set_visible(qr_picture, line != NULL);
  gtk_widget_set_visible(link_button, line != NULL);
  gtk_widget_set_visible(qr_missing, line == NULL);
  if (line == NULL) return;
  g_free(phone_link);
  phone_link = g_strdup(field(line, 2));
  if (g_strcmp0(last_qr, field(line, 1)) == 0) return;
  g_free(last_qr);
  last_qr = g_strdup(field(line, 1));
  gsize size = 0;
  guchar *png = g_base64_decode(last_qr, &size);
  GBytes *bytes = g_bytes_new_take(png, size);
  GdkTexture *texture = gdk_texture_new_from_bytes(bytes, NULL);
  if (texture != NULL) { // one dot of the picture for one of the screen keeps it sharp
    gtk_image_set_from_paintable(GTK_IMAGE(qr_picture), GDK_PAINTABLE(texture));
    gtk_image_set_pixel_size(GTK_IMAGE(qr_picture), gdk_texture_get_width(texture));
    g_object_unref(texture);
  }
  g_bytes_unref(bytes);
}

static void show_games(void) {
  if (!changed(game_list, "game", 7)) return;
  EACH("game", line) {
    GtkWidget *row = box_new(GTK_ORIENTATION_HORIZONTAL, 10), *text = box_new(GTK_ORIENTATION_VERTICAL, 2), *dot = dot_new();
    set_dot(dot, flag(line, 1));
    add(row, dot);
    add(text, label_new(field(line, 2), "strong"));
    char **parts = g_strsplit(field(line, 3), "\n", 2);
    add(text, label_new(parts[0], NULL));
    if (parts[0] != NULL && parts[1] != NULL) add(text, label_new(parts[1], "detail"));
    g_strfreev(parts);
    if (*field(line, 4) != 0) {
      GtkWidget *b = button_new(field(line, 4), field(line, 5), field(line, 6));
      if (flag(line, 7)) gtk_widget_add_css_class(b, "suggested-action");
      gtk_widget_set_margin_top(b, 6);
      add(text, b);
    }
    gtk_widget_set_hexpand(text, TRUE);
    add(row, text);
    add(game_list, row);
  }
}

static void show_state(void) {
  char **qr = NULL;
  EACH("info", line) {
    char *text = g_strdup_printf("Live gauges for My Summer Car and My Winter Car. Version %s", field(line, 1));
    gtk_label_set_text(GTK_LABEL(version_label), text);
    g_free(text);
    int phones = atoi(field(line, 2));
    text = phones == 0 ? g_strdup("No phone is connected right now.") : phones == 1 ? g_strdup("One phone is connected.") : g_strdup_printf("%d phones are connected.", phones);
    gtk_label_set_text(GTK_LABEL(phones_label), text);
    g_free(text);
    text = g_strdup_printf("If the page does not open on the phone, allow TCP port %s in this PC's firewall.", field(line, 3));
    gtk_label_set_text(GTK_LABEL(firewall_label), text);
    g_free(text);
  }
  EACH("now", line) {
    set_dot(status_dot, flag(line, 1));
    gtk_label_set_text(GTK_LABEL(status_title), field(line, 2));
    gtk_label_set_text(GTK_LABEL(status_detail), field(line, 3));
    gboolean demo = *field(line, 4) != 0, real = flag(line, 5);
    gtk_widget_set_visible(demo_summer, !demo && !real);
    gtk_widget_set_visible(demo_winter, !demo && !real);
    gtk_widget_set_visible(demo_stop, demo);
  }
  EACH("search", line) {
    gboolean searching = flag(line, 1);
    gtk_widget_set_sensitive(search_button, !searching);
    gtk_button_set_label(GTK_BUTTON(search_button), searching ? "Searching…" : "Search for games");
  }
  EACH("qr", line) qr = line;
  show_qr(qr);
  show_games();
  EACH("car", line) {
    char *text = *field(line, 1) != 0 ? g_strdup_printf("%s, most worn part first", field(line, 1)) : g_strdup("");
    set_note(car_label, text);
    fill_meters(wear_list, "wear", *field(line, 1) != 0 ? "The game does not tell the wear of this car." : "Sit in a car to read its condition.");
    g_free(text);
  }
  gtk_widget_set_visible(other_heading, fill_facts(other_list, "other"));
  fill_meters(need_list, "need", "Load a save to see how you are doing.");
  fill_facts(fact_list, "fact");
  cluster_describe(KOJE_CLUSTER(cluster));
}

static void append_log(const char *text) {
  GtkTextIter end;
  gtk_text_buffer_get_end_iter(log_buffer, &end);
  gtk_text_buffer_insert(log_buffer, &end, text, -1);
  gtk_text_buffer_insert(log_buffer, &end, "\n", 1);
  int extra = gtk_text_buffer_get_line_count(log_buffer) - 1000;
  if (extra > 0) {
    GtkTextIter from, to;
    gtk_text_buffer_get_start_iter(log_buffer, &from);
    gtk_text_buffer_get_iter_at_line(log_buffer, &to, extra);
    gtk_text_buffer_delete(log_buffer, &from, &to);
  }
  gtk_text_buffer_get_end_iter(log_buffer, &end);
  gtk_text_buffer_place_cursor(log_buffer, &end);
  gtk_text_view_scroll_mark_onscreen(GTK_TEXT_VIEW(log_view), gtk_text_buffer_get_insert(log_buffer));
}

static void handle(char *text) {
  char **line = g_strsplit(text, "\t", -1);
  for (char **f = line; *f != NULL; f++) {
    char *plain = g_strcompress(*f);
    if (!g_utf8_validate(plain, -1, NULL)) {
      char *valid = g_utf8_make_valid(plain, -1);
      g_free(plain);
      plain = valid;
    }
    g_free(*f);
    *f = plain;
  }
  if (line[0] == NULL) {
    // an empty line
  } else if (strcmp(line[0], "live") == 0) {
    cluster_update(KOJE_CLUSTER(cluster), line);
  } else if (strcmp(line[0], "end") == 0) {
    show_state();
    g_ptr_array_set_size(block, 0);
    if (!gtk_widget_get_visible(window)) gtk_window_present(GTK_WINDOW(window));
  } else if (strcmp(line[0], "note") == 0) {
    set_note(strcmp(field(line, 1), "report") == 0 ? report_note : games_note, field(line, 2));
  } else if (strcmp(line[0], "log") == 0) {
    append_log(field(line, 1));
  } else if (strcmp(line[0], "show") == 0) {
    if (*field(line, 1) != 0) gtk_window_set_startup_id(GTK_WINDOW(window), field(line, 1));
    gtk_window_unminimize(GTK_WINDOW(window));
    gtk_window_present(GTK_WINDOW(window));
  } else {
    g_ptr_array_add(block, line);
    return;
  }
  g_strfreev(line);
}

static void read_done(GObject *source, GAsyncResult *result, gpointer unused) {
  char *text = g_data_input_stream_read_line_finish(G_DATA_INPUT_STREAM(source), result, NULL, NULL);
  if (text == NULL) { // the program is gone
    g_main_loop_quit(loop);
    return;
  }
  handle(text);
  g_free(text);
  g_data_input_stream_read_line_async(G_DATA_INPUT_STREAM(source), G_PRIORITY_DEFAULT, NULL, read_done, NULL);
}

// ---- actions that need more than one line ----

static void folder_chosen(GtkNativeDialog *dialog, int response, gpointer unused) {
  if (response == GTK_RESPONSE_ACCEPT) {
    GFile *file = gtk_file_chooser_get_file(GTK_FILE_CHOOSER(dialog));
    char *path = file != NULL ? g_file_get_path(file) : NULL;
    if (path != NULL) send_line("addgame", path);
    g_free(path);
    g_clear_object(&file);
  }
  g_object_unref(dialog);
}

static void choose_folder(GtkButton *button, gpointer unused) {
  GtkFileChooserNative *dialog =
      gtk_file_chooser_native_new("Choose the game folder", GTK_WINDOW(window), GTK_FILE_CHOOSER_ACTION_SELECT_FOLDER, "Choose", "Cancel");
  gtk_native_dialog_set_modal(GTK_NATIVE_DIALOG(dialog), TRUE);
  g_signal_connect(dialog, "response", G_CALLBACK(folder_chosen), NULL);
  gtk_native_dialog_show(GTK_NATIVE_DIALOG(dialog));
}

static gboolean label_back(gpointer button) {
  gtk_button_set_label(GTK_BUTTON(button), g_object_get_data(G_OBJECT(button), "label"));
  return G_SOURCE_REMOVE;
}

// copy puts the launch option, the link or the log on the clipboard and says so on the button for a moment.
static void copy(GtkButton *button, gpointer what) {
  char *text;
  if (g_str_equal(what, "log")) {
    GtkTextIter from, to;
    gtk_text_buffer_get_bounds(log_buffer, &from, &to);
    text = gtk_text_buffer_get_text(log_buffer, &from, &to, FALSE);
  } else {
    text = g_strdup(g_str_equal(what, "link") ? phone_link : LAUNCH_OPTION);
  }
  gdk_clipboard_set_text(gtk_widget_get_clipboard(GTK_WIDGET(button)), text != NULL ? text : "");
  g_free(text);
  gtk_button_set_label(button, "Copied");
  g_timeout_add(1500, label_back, button);
}

static GtkWidget *copy_button(const char *label, const char *what) {
  GtkWidget *b = button_new(label, NULL, NULL);
  g_object_set_data(G_OBJECT(b), "label", (gpointer)label);
  g_signal_connect(b, "clicked", G_CALLBACK(copy), (gpointer)what);
  return b;
}

static gboolean closed(GtkWindow *w, gpointer unused) {
  g_main_loop_quit(loop);
  return FALSE;
}

// ---- only the gauges ----

static void set_margins(int size) {
  gtk_widget_set_margin_top(page, size);
  gtk_widget_set_margin_bottom(page, size);
  gtk_widget_set_margin_start(page, size);
  gtk_widget_set_margin_end(page, size);
}

static void set_full(gboolean on) {
  if (full == on) return;
  full = on;
  gtk_widget_set_visible(header, !on);
  gtk_widget_set_visible(status_row, !on);
  gtk_widget_set_visible(lists, !on);
  gtk_widget_set_vexpand(cluster, on);
  set_margins(on ? 0 : 18);
  g_clear_object(&KOJE_CLUSTER(cluster)->face);
  gtk_widget_queue_resize(cluster);
  if (on) {
    gtk_stack_set_visible_child_name(GTK_STACK(stack), "dash");
    gtk_window_fullscreen(GTK_WINDOW(window));
  } else {
    gtk_window_unfullscreen(GTK_WINDOW(window));
  }
}

static void go_full(GtkButton *button, gpointer unused) { set_full(TRUE); }

// The window manager can end full screen by itself.
static void fullscreen_changed(GObject *w, GParamSpec *unused, gpointer unused_too) {
  if (full && !gtk_window_is_fullscreen(GTK_WINDOW(w)) && g_object_get_data(w, "was-full") != NULL) set_full(FALSE);
  g_object_set_data(w, "was-full", gtk_window_is_fullscreen(GTK_WINDOW(w)) ? w : NULL);
}

static gboolean key_pressed(GtkEventControllerKey *keys, guint key, guint code, GdkModifierType state, gpointer unused) {
  if (key == GDK_KEY_F11)
    set_full(!full);
  else if (key == GDK_KEY_Escape && full)
    set_full(FALSE);
  else
    return FALSE;
  return TRUE;
}

static void double_clicked(GtkGestureClick *gesture, int presses, double x, double y, gpointer unused) {
  if (presses == 2) set_full(!full);
}

// ---- light and dark ----

static const char *const themes[] = {"system", "light", "dark", NULL};
static guint theme;          // index into themes
static guint desktop_scheme; // from the desktop: 0 no preference, 1 dark, 2 light

// Plain GTK does not follow the desktop's setting by itself. A choice of the user's own also replaces the GTK theme, as
// some themes exist in one brightness only.
static void apply_theme(void) {
  GtkSettings *settings = gtk_settings_get_default();
  gtk_settings_reset_property(settings, "gtk-theme-name");
  gtk_settings_reset_property(settings, "gtk-application-prefer-dark-theme");
  if (theme != 0)
    g_object_set(settings, "gtk-theme-name", "Default", "gtk-application-prefer-dark-theme", theme == 2, NULL);
  else if (desktop_scheme != 0)
    g_object_set(settings, "gtk-application-prefer-dark-theme", desktop_scheme == 1, NULL);
}

static void theme_chosen(GObject *list, GParamSpec *unused, gpointer unused_too) {
  guint selected = gtk_drop_down_get_selected(GTK_DROP_DOWN(list));
  if (selected >= 3 || selected == theme) return;
  theme = selected;
  apply_theme();
  send_line("theme", themes[theme]);
}

static void apply_scheme(GVariant *value) {
  while (g_variant_is_of_type(value, G_VARIANT_TYPE_VARIANT)) {
    GVariant *inner = g_variant_get_variant(value);
    g_variant_unref(value);
    value = inner;
  }
  if (g_variant_is_of_type(value, G_VARIANT_TYPE_UINT32)) {
    desktop_scheme = g_variant_get_uint32(value);
    apply_theme();
  }
  g_variant_unref(value);
}

static void scheme_read(GObject *source, GAsyncResult *result, gpointer unused) {
  GVariant *reply = g_dbus_connection_call_finish(G_DBUS_CONNECTION(source), result, NULL);
  if (reply == NULL) return;
  apply_scheme(g_variant_get_child_value(reply, 0));
  g_variant_unref(reply);
}

static void scheme_changed(GDBusConnection *bus, const char *sender, const char *path, const char *iface, const char *signal, GVariant *args,
                           gpointer unused) {
  const char *group, *key;
  GVariant *value;
  if (!g_variant_is_of_type(args, G_VARIANT_TYPE("(ssv)"))) return;
  g_variant_get(args, "(&s&sv)", &group, &key, &value);
  if (strcmp(group, "org.freedesktop.appearance") == 0 && strcmp(key, "color-scheme") == 0)
    apply_scheme(value);
  else
    g_variant_unref(value);
}

static void bus_ready(GObject *source, GAsyncResult *result, gpointer unused) {
  GDBusConnection *bus = g_bus_get_finish(result, NULL);
  if (bus == NULL) return;
  g_dbus_connection_set_exit_on_close(bus, FALSE);
  const char *name = "org.freedesktop.portal.Desktop", *path = "/org/freedesktop/portal/desktop", *iface = "org.freedesktop.portal.Settings";
  g_dbus_connection_signal_subscribe(bus, name, iface, "SettingChanged", path, NULL, G_DBUS_SIGNAL_FLAGS_NONE, scheme_changed, NULL, NULL);
  g_dbus_connection_call(bus, name, path, iface, "Read", g_variant_new("(ss)", "org.freedesktop.appearance", "color-scheme"),
                         G_VARIANT_TYPE("(v)"), G_DBUS_CALL_FLAGS_NONE, 3000, NULL, scheme_read, NULL);
}

// ---- the window ----

static const char *css =
    ".section{border-radius:10px;padding:16px;}"
    ".heading{font-weight:bold;font-size:1.1em;}"
    ".title-big{font-weight:bold;font-size:1.45em;}"
    ".strong{font-weight:bold;}"
    ".detail{opacity:.7;font-size:.92em;}"
    ".success{color:#2a9d5c;}"
    ".qr{background:#fff;border-radius:8px;padding:4px;}"
    ".code{font-family:monospace;padding:9px 11px;border-radius:6px;background:alpha(currentColor,.09);}"
    ".log{font-family:monospace;font-size:.9em;padding:8px;}"
    ".meter levelbar>trough{padding:0;border:none;border-radius:4px;background:alpha(currentColor,.14);}"
    ".meter levelbar>trough>block{min-height:8px;border:none;border-radius:4px;background:none;}"
    ".meter levelbar>trough>block.filled{background:#2a9d5c;}"
    ".meter.bad levelbar>trough>block.filled{background:#d9482f;}"
    ".meter.bad>label:last-child{color:mix(#d9482f,currentColor,.25);font-weight:bold;}";

static GtkWidget *columns_new(void) {
  GtkWidget *columns = box_new(GTK_ORIENTATION_HORIZONTAL, 14);
  gtk_box_set_homogeneous(GTK_BOX(columns), TRUE);
  return columns;
}

static GtkWidget *build_dashboard(void) {
  GtkWidget *dash = box_new(GTK_ORIENTATION_VERTICAL, 14), *box, *frame;

  status_row = box_new(GTK_ORIENTATION_HORIZONTAL, 10);
  add(status_row, status_dot = dot_new());
  box = box_new(GTK_ORIENTATION_VERTICAL, 0);
  gtk_widget_set_hexpand(box, TRUE);
  add(box, status_title = label_new("", "strong"));
  add(box, status_detail = label_new("", "detail"));
  add(status_row, box);
  add(status_row, demo_summer = button_new("Summer demo", "demo", "msc"));
  add(status_row, demo_winter = button_new("Winter demo", "demo", "mwc"));
  add(status_row, demo_stop = button_new("Stop demo", "demo", ""));
  gtk_widget_set_visible(demo_stop, FALSE);
  GtkWidget *wide = button_new("Full screen", NULL, NULL);
  gtk_widget_set_tooltip_text(wide, "Only the gauges. F11 or a double click on them does the same.");
  g_signal_connect(wide, "clicked", G_CALLBACK(go_full), NULL);
  add(status_row, wide);
  add(dash, status_row);

  cluster = g_object_new(CLUSTER_TYPE, NULL);
  GtkGesture *click = gtk_gesture_click_new();
  g_signal_connect(click, "pressed", G_CALLBACK(double_clicked), NULL);
  gtk_widget_add_controller(cluster, GTK_EVENT_CONTROLLER(click));
  add(dash, cluster);

  lists = columns_new();
  add(dash, lists);
  box = card_new("Car condition", &frame);
  add(lists, frame);
  add(box, car_label = label_new("", "detail"));
  add(box, wear_list = box_new(GTK_ORIENTATION_VERTICAL, 8));
  add(box, other_heading = label_new("Fluids and filters", "heading"));
  gtk_widget_set_margin_top(other_heading, 6);
  add(box, other_list = box_new(GTK_ORIENTATION_VERTICAL, 8));
  box = card_new("You", &frame);
  add(lists, frame);
  add(box, need_list = box_new(GTK_ORIENTATION_VERTICAL, 8));
  add(box, fact_list = box_new(GTK_ORIENTATION_VERTICAL, 8));
  return dash;
}

static GtkWidget *build_setup(void) {
  GtkWidget *setup = box_new(GTK_ORIENTATION_VERTICAL, 14), *columns = columns_new(), *left = box_new(GTK_ORIENTATION_VERTICAL, 14), *box, *frame, *row;
  add(setup, columns);
  gtk_widget_set_vexpand(columns, FALSE); // the cards are as tall as each other, but not as the window
  add(columns, left);

  box = card_new("1. Set up your games", &frame);
  add(left, frame);
  add(box, game_list = box_new(GTK_ORIENTATION_VERTICAL, 14));
  add(box, games_note = label_new("", "strong"));
  gtk_widget_set_visible(games_note, FALSE);
  row = box_new(GTK_ORIENTATION_HORIZONTAL, 8);
  add(row, search_button = button_new("Search for games", "search", NULL));
  GtkWidget *choose = button_new("Choose folder…", NULL, NULL);
  g_signal_connect(choose, "clicked", G_CALLBACK(choose_folder), NULL);
  add(row, choose);
  add(box, row);

  box = card_new("2. Set the Steam launch option", &frame);
  add(left, frame);
  gtk_widget_set_vexpand(frame, TRUE);
  add(box, label_new("Under Proton, mods only load with this line. In Steam, right-click each game, choose Properties and paste it into Launch "
                     "Options.", NULL));
  GtkWidget *option = label_new(LAUNCH_OPTION, "code");
  gtk_label_set_selectable(GTK_LABEL(option), TRUE);
  gtk_widget_set_focusable(option, FALSE);
  add(box, option);
  add(box, copy_button("Copy", "option"));

  box = card_new("3. Connect your phone", &frame);
  add(columns, frame);
  add(box, label_new("Scan this with your phone's camera. Phone and PC must be in the same network.", NULL));
  qr_picture = gtk_image_new();
  gtk_accessible_update_property(GTK_ACCESSIBLE(qr_picture), GTK_ACCESSIBLE_PROPERTY_LABEL, "QR code that opens the dashboard on your phone", -1);
  gtk_widget_set_halign(qr_picture, GTK_ALIGN_START);
  gtk_widget_add_css_class(qr_picture, "qr");
  add(box, qr_picture);
  add(box, qr_missing = label_new("No network connection found.", "strong"));
  add(box, link_button = copy_button("Copy link", "link"));
  add(box, phones_label = label_new("", NULL));
  add(box, label_new("Keep this window open while you play. You can minimise it.", NULL));
  add(box, firewall_label = label_new("", "detail"));

  box = card_new("Is a gauge empty or wrong?", &frame);
  add(setup, frame);
  add(box, label_new("Sit in that car with the engine running, then save a car report. It lists every number the game keeps for the car, so that the "
                     "gauge can be pointed at the right one.", NULL));
  add(box, button_new("Save car report", "report", NULL));
  report_note = label_new("", "strong");
  gtk_label_set_selectable(GTK_LABEL(report_note), TRUE);
  gtk_widget_set_focusable(report_note, FALSE);
  gtk_widget_set_visible(report_note, FALSE);
  add(box, report_note);

  GtkWidget *expander = gtk_expander_new("Log"), *log_box = box_new(GTK_ORIENTATION_VERTICAL, 8), *scroll = gtk_scrolled_window_new();
  log_view = gtk_text_view_new();
  log_buffer = gtk_text_view_get_buffer(GTK_TEXT_VIEW(log_view));
  gtk_text_view_set_editable(GTK_TEXT_VIEW(log_view), FALSE);
  gtk_text_view_set_cursor_visible(GTK_TEXT_VIEW(log_view), FALSE);
  gtk_text_view_set_wrap_mode(GTK_TEXT_VIEW(log_view), GTK_WRAP_WORD_CHAR);
  gtk_text_view_set_accepts_tab(GTK_TEXT_VIEW(log_view), FALSE);
  gtk_widget_add_css_class(log_view, "log");
  gtk_scrolled_window_set_child(GTK_SCROLLED_WINDOW(scroll), log_view);
  gtk_scrolled_window_set_min_content_height(GTK_SCROLLED_WINDOW(scroll), 180);
  gtk_scrolled_window_set_has_frame(GTK_SCROLLED_WINDOW(scroll), TRUE);
  gtk_widget_set_margin_top(log_box, 8);
  add(log_box, scroll);
  add(log_box, copy_button("Copy log", "log"));
  gtk_expander_set_child(GTK_EXPANDER(expander), log_box);
  add(setup, expander);
  return setup;
}

static GtkWidget *build(const char *first) {
  page = box_new(GTK_ORIENTATION_VERTICAL, 14);
  set_margins(18);

  header = box_new(GTK_ORIENTATION_HORIZONTAL, 14);
  GtkWidget *logo = gtk_image_new_from_icon_name("kojelauta");
  gtk_image_set_pixel_size(GTK_IMAGE(logo), 56);
  gtk_widget_set_visible(logo, gtk_icon_theme_has_icon(gtk_icon_theme_get_for_display(gdk_display_get_default()), "kojelauta"));
  add(header, logo);
  GtkWidget *box = box_new(GTK_ORIENTATION_VERTICAL, 2);
  gtk_widget_set_valign(box, GTK_ALIGN_CENTER);
  gtk_widget_set_hexpand(box, TRUE);
  add(box, label_new(APP, "title-big"));
  add(box, version_label = label_new("", "detail"));
  add(header, box);

  stack = gtk_stack_new();
  // Pages of one size would also make GTK ask the hidden page for its width without line breaks, and widen the window.
  gtk_stack_set_vhomogeneous(GTK_STACK(stack), FALSE);
  gtk_stack_set_hhomogeneous(GTK_STACK(stack), FALSE);
  gtk_stack_add_titled(GTK_STACK(stack), build_dashboard(), "dash", "Dashboard");
  gtk_stack_add_titled(GTK_STACK(stack), build_setup(), "setup", "Setup");
  gtk_stack_set_visible_child_name(GTK_STACK(stack), g_str_equal(first, "dash") ? "dash" : "setup");
  GtkWidget *switcher = gtk_stack_switcher_new();
  gtk_stack_switcher_set_stack(GTK_STACK_SWITCHER(switcher), GTK_STACK(stack));
  gtk_widget_set_valign(switcher, GTK_ALIGN_CENTER);
  add(header, switcher);

  const char *const names[] = {"System", "Light", "Dark", NULL};
  GtkWidget *appearance = gtk_drop_down_new_from_strings(names);
  gtk_drop_down_set_selected(GTK_DROP_DOWN(appearance), theme);
  gtk_widget_set_valign(appearance, GTK_ALIGN_CENTER);
  gtk_widget_set_tooltip_text(appearance, "Appearance");
  gtk_accessible_update_property(GTK_ACCESSIBLE(appearance), GTK_ACCESSIBLE_PROPERTY_LABEL, "Appearance", -1);
  g_signal_connect(appearance, "notify::selected", G_CALLBACK(theme_chosen), NULL);
  add(header, appearance);
  add(page, header);
  add(page, stack);
  return page;
}

static void close_clicked(GtkButton *button, gpointer unused) { g_main_loop_quit(loop); }

// The only message of a program that could not start.
static void build_error(const char *text) {
  page = box_new(GTK_ORIENTATION_VERTICAL, 14);
  set_margins(24);
  add(page, label_new("Kojelauta did not start", "heading"));
  GtkWidget *message = label_new(text, NULL);
  gtk_label_set_max_width_chars(GTK_LABEL(message), 60);
  gtk_label_set_selectable(GTK_LABEL(message), TRUE);
  gtk_widget_set_focusable(message, FALSE);
  add(page, message);
  GtkWidget *button = button_new("Close", NULL, NULL);
  gtk_widget_set_halign(button, GTK_ALIGN_END);
  g_signal_connect(button, "clicked", G_CALLBACK(close_clicked), NULL);
  add(page, button);
  gtk_window_set_child(GTK_WINDOW(window), page);
  gtk_window_set_default_widget(GTK_WINDOW(window), button);
  gtk_widget_grab_focus(button);
}

// Usage: window <theme> dash|setup, or window <theme> error <text>
int main(int argc, char **argv) {
  // The desktop finds the menu entry's icon through this name.
  g_set_prgname("kojelauta");
  g_set_application_name(APP);
  if (!gtk_init_check()) return 3;
  for (guint i = 0; argc > 1 && themes[i] != NULL; i++)
    if (strcmp(argv[1], themes[i]) == 0) theme = i;
  apply_theme();
  loop = g_main_loop_new(NULL, FALSE);
  block = g_ptr_array_new_with_free_func((GDestroyNotify)g_strfreev);

  GtkCssProvider *style = gtk_css_provider_new();
  gtk_css_provider_load_from_data(style, css, -1);
  gtk_style_context_add_provider_for_display(gdk_display_get_default(), GTK_STYLE_PROVIDER(style), GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
  gtk_window_set_default_icon_name("kojelauta");

  window = gtk_window_new();
  gtk_window_set_title(GTK_WINDOW(window), APP);
  g_signal_connect(window, "close-request", G_CALLBACK(closed), NULL);
  g_bus_get(G_BUS_TYPE_SESSION, NULL, bus_ready, NULL);
  if (argc > 3 && g_str_equal(argv[2], "error")) {
    build_error(argv[3]);
    gtk_window_present(GTK_WINDOW(window));
    g_main_loop_run(loop);
    return 0;
  }
  gtk_window_set_default_size(GTK_WINDOW(window), 900, 780);
  GtkWidget *scroll = gtk_scrolled_window_new();
  gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(scroll), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
  gtk_scrolled_window_set_child(GTK_SCROLLED_WINDOW(scroll), build(argc > 2 ? argv[2] : "setup"));
  gtk_window_set_child(GTK_WINDOW(window), scroll);
  g_signal_connect(window, "notify::fullscreened", G_CALLBACK(fullscreen_changed), NULL);
  GtkEventController *keys = gtk_event_controller_key_new();
  g_signal_connect(keys, "key-pressed", G_CALLBACK(key_pressed), NULL);
  gtk_widget_add_controller(window, keys);
  // The window comes up with the first state. GTK remembers for a hidden page how its boxes want to be measured, and an empty
  // list would be measured wrongly from then on.
  send_line("ready", NULL);

  GInputStream *in = g_unix_input_stream_new(STDIN_FILENO, FALSE);
  g_data_input_stream_read_line_async(g_data_input_stream_new(in), G_PRIORITY_DEFAULT, NULL, read_done, NULL);
  g_main_loop_run(loop);
  return 0;
}
