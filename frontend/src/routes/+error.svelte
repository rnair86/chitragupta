<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
</script>

<section class="page-header" aria-labelledby="error-heading">
  <h1 id="error-heading">Page not found</h1>
  <p class="lead">
    {page.error?.message || 'The requested page does not exist in this build.'}
  </p>
</section>

<div class="panel">
  <a class="button" href={resolve('/')}>Return to overview</a>
</div>
