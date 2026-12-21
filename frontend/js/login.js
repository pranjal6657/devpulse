const $ = s => document.querySelector(s);
const loginForm = $('#login-form');
const registerForm = $('#register-form');
const forgotForm = $('#forgot-form');
const resetForm = $('#reset-form');
const feedback = $('#feedback');
const resetToken = new URLSearchParams(location.search).get('reset');

function message(text, isError = false) {
  feedback.textContent = text;
  feedback.hidden = !text;
  feedback.classList.toggle('error', isError);
  feedback.setAttribute('role', isError ? 'alert' : 'status');
}

function showScreen(screen, focus) {
  loginForm.hidden = screen !== 'login';
  registerForm.hidden = screen !== 'register';
  forgotForm.hidden = screen !== 'forgot';
  resetForm.hidden = screen !== 'reset';
  message('');
  if (focus) $(`#${focus}`).focus();
}

function setBusy(form, busy) {
  const button = form.querySelector('.go');
  button.disabled = busy;
  button.classList.toggle('busy', busy);
}

async function postJSON(path, body) {
  const response = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'devpulse' },
    body: JSON.stringify(body),
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(data.error || 'Something went wrong. Please try again.');
  return data;
}

if (resetToken) {
  showScreen('reset', 'new-password');
} else {
  fetch('/api/auth/me').then(r => {
    if (r.ok) location.replace('app.html');
  }).catch(() => {});
}

document.querySelectorAll('.reveal').forEach(button => {
  button.addEventListener('click', () => {
    const input = $(`#${button.dataset.target}`);
    const visible = input.type === 'password';
    input.type = visible ? 'text' : 'password';
    button.textContent = visible ? 'Hide' : 'Show';
    button.setAttribute('aria-label', `${visible ? 'Hide' : 'Show'} password`);
    button.setAttribute('aria-pressed', visible);
  });
});

$('#show-forgot').addEventListener('click', () => {
  $('#recovery-email').value = $('#email').value;
  showScreen('forgot', 'recovery-email');
});

$('#show-register').addEventListener('click', () => showScreen('register', 'register-username'));

document.querySelectorAll('.back-button').forEach(button => {
  button.addEventListener('click', () => {
    if (button.closest('form') === forgotForm) $('#email').value = $('#recovery-email').value;
    showScreen(button.dataset.screen, 'email');
  });
});

loginForm.addEventListener('submit', async event => {
  event.preventDefault();
  message('');
  const email = $('#email').value.trim();
  const password = $('#password').value;
  if (!email || !password) {
    message('Enter your email address and password.', true);
    return;
  }
  setBusy(loginForm, true);
  try {
    await postJSON('/api/auth/login', { email, password });
    location.replace('app.html');
  } catch (error) {
    message(error.message || 'Sign in failed. Please try again.', true);
    $('#password').value = '';
    $('#password').focus();
  } finally {
    setBusy(loginForm, false);
  }
});

registerForm.addEventListener('submit', async event => {
  event.preventDefault();
  message('');
  const username = $('#register-username').value.trim().toLowerCase();
  const email = $('#register-email').value.trim().toLowerCase();
  const password = $('#register-password').value;
  if (!/^[a-z0-9._-]{3,40}$/.test(username)) {
    message('Username must be 3 to 40 characters and use letters, numbers, dots, underscores or hyphens.', true);
    $('#register-username').focus();
    return;
  }
  if (!$('#register-email').checkValidity()) {
    message('Enter a valid email address.', true);
    $('#register-email').focus();
    return;
  }
  if (password.length < 10 || password.length > 128) {
    message('Your password must be 10 to 128 characters.', true);
    $('#register-password').focus();
    return;
  }
  if (password !== $('#register-confirm').value) {
    message('The passwords do not match.', true);
    $('#register-confirm').focus();
    return;
  }
  setBusy(registerForm, true);
  try {
    await postJSON('/api/auth/register', { username, email, password });
    location.replace('app.html');
  } catch (error) {
    message(error.message || 'We could not create your account. Please try again.', true);
    $('#register-password').value = '';
    $('#register-confirm').value = '';
    $('#register-password').focus();
  } finally {
    setBusy(registerForm, false);
  }
});

forgotForm.addEventListener('submit', async event => {
  event.preventDefault();
  message('');
  const email = $('#recovery-email').value.trim();
  if (!email) {
    message('Enter the email address linked to your account.', true);
    return;
  }
  setBusy(forgotForm, true);
  try {
    const result = await postJSON('/api/auth/forgot-password', { email });
    message(result.message);
  } catch (error) {
    message(error.message || 'We could not send a reset link. Please try again.', true);
  } finally {
    setBusy(forgotForm, false);
  }
});

resetForm.addEventListener('submit', async event => {
  event.preventDefault();
  message('');
  const password = $('#new-password').value;
  if (!resetToken) {
    message('This reset link is invalid or has expired. Request a new one.', true);
    return;
  }
  if (password.length < 10 || password.length > 128) {
    message('Your password must be 10 to 128 characters.', true);
    return;
  }
  if (password !== $('#confirm-password').value) {
    message('The passwords do not match.', true);
    $('#confirm-password').focus();
    return;
  }
  setBusy(resetForm, true);
  try {
    await postJSON('/api/auth/reset-password', { token: resetToken, password });
    history.replaceState(null, '', location.pathname);
    $('#password').value = '';
    $('#new-password').value = '';
    $('#confirm-password').value = '';
    showScreen('login', 'email');
    message('Your password has been reset. Sign in with your new password.');
  } catch (error) {
    message(error.message || 'We could not reset your password. Request a new link and try again.', true);
  } finally {
    setBusy(resetForm, false);
  }
});
